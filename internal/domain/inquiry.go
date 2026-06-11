package domain

import (
	"context"
	"time"
)

const (
	InquiryNew       = "new"
	InquiryContacted = "contacted"
	InquiryClosed    = "closed"
)

type Inquiry struct {
	ID        string    `json:"id" bson:"_id"`
	Name      string    `json:"name" bson:"name"`
	Email     string    `json:"email" bson:"email"`
	Phone     string    `json:"phone" bson:"phone"`
	ProductID string    `json:"productId" bson:"productId"`
	Message   string    `json:"message" bson:"message"`
	Status    string    `json:"status" bson:"status"`
	CreatedAt time.Time `json:"createdAt" bson:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt" bson:"updatedAt"`
}

type InquiryFilter struct {
	Status string
	Sort   string
	Order  string
	Limit  int
	Offset int
}

type InquiryRepository interface {
	Create(ctx context.Context, i *Inquiry) error
	Update(ctx context.Context, i *Inquiry) error
	GetByID(ctx context.Context, id string) (*Inquiry, error)
	List(ctx context.Context, f InquiryFilter) ([]Inquiry, int, error)
	CountByStatus(ctx context.Context, status string) (int, error)
}
