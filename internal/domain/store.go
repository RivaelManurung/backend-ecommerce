// Package domain holds entities and repository interfaces. It must not import
// any web framework or database driver — those live in the store/ adapters.
package domain

import (
	"context"
	"errors"
)

// ErrNotFound is the sentinel repositories return when a record is absent.
// Services translate it into an apperror.NotFound.
var ErrNotFound = errors.New("record not found")

// Actor identifies who performed a mutation (for audit logging).
type Actor struct {
	ID    string
	Email string
}

// Store aggregates every repository behind one interface so the wiring layer
// can swap implementations (in-memory vs MongoDB) by configuration alone.
type Store interface {
	Users() UserRepository
	Categories() CategoryRepository
	Products() ProductRepository
	Carts() CartRepository
	Wishlists() WishlistRepository
	Orders() OrderRepository
	Coupons() CouponRepository
	Reviews() ReviewRepository
	Inquiries() InquiryRepository
	Settings() SettingRepository
	AuditLogs() AuditLogRepository
	Close(ctx context.Context) error
}
