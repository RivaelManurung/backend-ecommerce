package domain

import (
	"context"
	"time"
)

const (
	CategoryActive   = "active"
	CategoryInactive = "inactive"
)

type Category struct {
	ID          string    `json:"id" bson:"_id"`
	Name        string    `json:"name" bson:"name"`
	Slug        string    `json:"slug" bson:"slug"`
	Description string    `json:"description" bson:"description"`
	Status      string    `json:"status" bson:"status"`
	SortOrder   int       `json:"sortOrder" bson:"sortOrder"`
	CreatedAt   time.Time `json:"createdAt" bson:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt" bson:"updatedAt"`
}

// CategoryFilter drives list queries. Empty string fields are ignored.
type CategoryFilter struct {
	Search string
	Status string
	Sort   string
	Order  string
	Limit  int
	Offset int
}

type CategoryRepository interface {
	Create(ctx context.Context, c *Category) error
	Update(ctx context.Context, c *Category) error
	Delete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*Category, error)
	GetBySlug(ctx context.Context, slug string) (*Category, error)
	SlugExists(ctx context.Context, slug, excludeID string) (bool, error)
	List(ctx context.Context, f CategoryFilter) ([]Category, int, error)
	Count(ctx context.Context) (int, error)
}
