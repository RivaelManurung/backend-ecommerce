package domain

import (
	"context"
	"time"
)

const (
	RoleAdmin      = "admin"
	RoleSuperAdmin = "super_admin"
	// RoleCustomer is a self-registered storefront shopper. Customers can
	// authenticate but have no access to any /admin route.
	RoleCustomer = "customer"
)

// User is an authenticated account (back-office admin or storefront customer).
type User struct {
	ID           string     `json:"id" bson:"_id"`
	Name         string     `json:"name" bson:"name"`
	Email        string     `json:"email" bson:"email"`
	PasswordHash string     `json:"-" bson:"passwordHash"`
	Role         string     `json:"role" bson:"role"`
	Active       bool       `json:"active" bson:"active"`
	ResetHash    string     `json:"-" bson:"resetHash"`             // sha256 of the active reset token
	ResetExpiry  *time.Time `json:"-" bson:"resetExpiry,omitempty"` // reset token expiry (nil = none)
	CreatedAt    time.Time  `json:"createdAt" bson:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt" bson:"updatedAt"`
}

// UserListFilter drives admin user/customer listings. Empty fields are ignored;
// Active is a tri-state (nil = any, &true = active only, &false = blocked only).
type UserListFilter struct {
	Role   string   // exact single role
	Roles  []string // match any of these roles (used for the admin/staff list)
	Search string
	Active *bool
	Limit  int
	Offset int
}

type UserRepository interface {
	Create(ctx context.Context, u *User) error
	GetByID(ctx context.Context, id string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	Update(ctx context.Context, u *User) error
	List(ctx context.Context, f UserListFilter) ([]User, int, error)
}
