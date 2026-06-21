package domain

import (
	"context"
	"time"
)

const (
	ProductDraft     = "draft"
	ProductPublished = "published"
	ProductArchived  = "archived"
)

type ProductImage struct {
	ID        string `json:"id" bson:"id"`
	URL       string `json:"url" bson:"url"`
	Alt       string `json:"alt" bson:"alt"`
	IsPrimary bool   `json:"isPrimary" bson:"isPrimary"`
	SortOrder int    `json:"sortOrder" bson:"sortOrder"`
}

type ProductVariant struct {
	ID     string `json:"id" bson:"id"`
	Name   string `json:"name" bson:"name"`
	SKU    string `json:"sku" bson:"sku"`
	Price  int    `json:"price" bson:"price"`
	Stock  int    `json:"stock" bson:"stock"`
	Weight int    `json:"weight" bson:"weight"` // grams, used for shipping cost
}

type Product struct {
	ID          string           `json:"id" bson:"_id"`
	Name        string           `json:"name" bson:"name"`
	Slug        string           `json:"slug" bson:"slug"`
	CategoryID  string           `json:"categoryId" bson:"categoryId"`
	Description string           `json:"description" bson:"description"`
	Status      string           `json:"status" bson:"status"`
	BasePrice   int              `json:"basePrice" bson:"basePrice"`
	Currency    string           `json:"currency" bson:"currency"`
	Images      []ProductImage   `json:"images" bson:"images"`
	Variants    []ProductVariant `json:"variants" bson:"variants"`
	CreatedAt   time.Time        `json:"createdAt" bson:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt" bson:"updatedAt"`

	// Category is a resolved summary for responses; never persisted.
	Category *CategorySummary `json:"category,omitempty" bson:"-"`
}

type CategorySummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// ProductFilter drives list queries. Empty string fields are ignored.
type ProductFilter struct {
	Search        string
	Status        string
	CategoryID    string
	CategorySlug  string
	OnlyPublished bool
	Sort          string
	Order         string
	Limit         int
	Offset        int
}

// StatusCounts is used by the dashboard.
type StatusCounts struct {
	Draft     int `json:"draft"`
	Published int `json:"published"`
	Archived  int `json:"archived"`
	Total     int `json:"total"`
}

type ProductRepository interface {
	Create(ctx context.Context, p *Product) error
	Update(ctx context.Context, p *Product) error
	Delete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*Product, error)
	GetBySlug(ctx context.Context, slug string) (*Product, error)
	SlugExists(ctx context.Context, slug, excludeID string) (bool, error)
	List(ctx context.Context, f ProductFilter) ([]Product, int, error)
	CountByCategory(ctx context.Context, categoryID string) (int, error)
	StatusCounts(ctx context.Context) (StatusCounts, error)
}
