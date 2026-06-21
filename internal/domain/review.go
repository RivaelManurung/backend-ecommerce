package domain

import (
	"context"
	"time"
)

// Review moderation statuses.
const (
	ReviewPending  = "pending"
	ReviewApproved = "approved"
	ReviewRejected = "rejected"
)

type Review struct {
	ID         string    `json:"id" bson:"_id"`
	ProductID  string    `json:"productId" bson:"productId"`
	UserID     string    `json:"userId" bson:"userId"`
	AuthorName string    `json:"authorName" bson:"authorName"`
	Rating     int       `json:"rating" bson:"rating"`
	Comment    string    `json:"comment" bson:"comment"`
	Status     string    `json:"status" bson:"status"`
	CreatedAt  time.Time `json:"createdAt" bson:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt" bson:"updatedAt"`
}

type ReviewFilter struct {
	ProductID string
	Status    string
	Limit     int
	Offset    int
}

type ReviewRepository interface {
	Create(ctx context.Context, r *Review) error
	GetByID(ctx context.Context, id string) (*Review, error)
	List(ctx context.Context, f ReviewFilter) ([]Review, int, error)
	Update(ctx context.Context, r *Review) error
	Delete(ctx context.Context, id string) error
}
