package domain

import (
	"context"
	"time"
)

// Coupon discount types.
const (
	CouponPercent = "percent" // Value is a percentage 1..100
	CouponFixed   = "fixed"   // Value is an absolute amount (IDR)
)

type Coupon struct {
	ID          string     `json:"id" bson:"_id"`
	Code        string     `json:"code" bson:"code"`
	Type        string     `json:"type" bson:"type"`
	Value       int        `json:"value" bson:"value"`
	MinSpend    int        `json:"minSpend" bson:"minSpend"`
	MaxDiscount int        `json:"maxDiscount" bson:"maxDiscount"` // cap for percent (0 = none)
	UsageLimit  int        `json:"usageLimit" bson:"usageLimit"`   // 0 = unlimited
	UsedCount   int        `json:"usedCount" bson:"usedCount"`
	Active      bool       `json:"active" bson:"active"`
	StartsAt    *time.Time `json:"startsAt,omitempty" bson:"startsAt,omitempty"`
	EndsAt      *time.Time `json:"endsAt,omitempty" bson:"endsAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt" bson:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt" bson:"updatedAt"`
}

type CouponFilter struct {
	Search string
	Active *bool
	Limit  int
	Offset int
}

type CouponRepository interface {
	Create(ctx context.Context, c *Coupon) error
	GetByID(ctx context.Context, id string) (*Coupon, error)
	GetByCode(ctx context.Context, code string) (*Coupon, error)
	List(ctx context.Context, f CouponFilter) ([]Coupon, int, error)
	Update(ctx context.Context, c *Coupon) error
	Delete(ctx context.Context, id string) error
}
