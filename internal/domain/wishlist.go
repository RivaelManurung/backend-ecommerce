package domain

import (
	"context"
	"time"
)

// Wishlist is a per-user set of saved product IDs. Like the cart, it stores only
// references; product details are resolved live on read. UserID is the key, so
// each user has exactly one wishlist.
type Wishlist struct {
	UserID     string    `json:"userId" bson:"_id"`
	ProductIDs []string  `json:"productIds" bson:"productIds"`
	UpdatedAt  time.Time `json:"updatedAt" bson:"updatedAt"`
}

type WishlistRepository interface {
	// Get returns the user's wishlist, or ErrNotFound when none exists yet.
	Get(ctx context.Context, userID string) (*Wishlist, error)
	// Save upserts the wishlist keyed by UserID.
	Save(ctx context.Context, w *Wishlist) error
	// Delete removes the user's wishlist entirely (idempotent).
	Delete(ctx context.Context, userID string) error
}
