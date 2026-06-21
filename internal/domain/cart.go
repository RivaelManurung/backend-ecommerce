package domain

import (
	"context"
	"time"
)

// CartItem is one line stored in a cart. It is keyed by VariantID (variant IDs
// are globally unique in this system); ProductID is retained for resolution and
// integrity checks at read time.
type CartItem struct {
	ProductID string `json:"productId" bson:"productId"`
	VariantID string `json:"variantId" bson:"variantId"`
	Quantity  int    `json:"quantity" bson:"quantity"`
}

// Cart is a per-user shopping cart. The user ID is the primary key, so every
// user has exactly one cart. Items are embedded (JSONB in Postgres) the same way
// products embed their variants/images, which keeps the repository tiny.
type Cart struct {
	UserID    string     `json:"userId" bson:"_id"`
	Items     []CartItem `json:"items" bson:"items"`
	UpdatedAt time.Time  `json:"updatedAt" bson:"updatedAt"`
}

type CartRepository interface {
	// Get returns the user's cart, or ErrNotFound when none exists yet.
	Get(ctx context.Context, userID string) (*Cart, error)
	// Save upserts the cart keyed by UserID.
	Save(ctx context.Context, c *Cart) error
	// Delete removes the user's cart entirely (idempotent: absent → nil).
	Delete(ctx context.Context, userID string) error
}
