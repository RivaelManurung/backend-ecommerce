package domain

import (
	"context"
	"time"
)

// Order status lifecycle.
const (
	OrderPending    = "pending"    // created, awaiting payment
	OrderPaid       = "paid"       // payment confirmed
	OrderProcessing = "processing" // being prepared
	OrderShipped    = "shipped"    // handed to courier
	OrderDelivered  = "delivered"  // received by customer
	OrderCompleted  = "completed"  // closed
	OrderCancelled  = "cancelled"
)

// OrderStatusTransitions defines the allowed forward moves an admin may apply.
// Cancellation is allowed from any pre-shipping state.
var OrderStatusTransitions = map[string][]string{
	OrderPending:    {OrderPaid, OrderCancelled},
	OrderPaid:       {OrderProcessing, OrderCancelled},
	OrderProcessing: {OrderShipped, OrderCancelled},
	OrderShipped:    {OrderDelivered},
	OrderDelivered:  {OrderCompleted},
	OrderCompleted:  {},
	OrderCancelled:  {},
}

// CanTransitionOrder reports whether from→to is a permitted status change.
func CanTransitionOrder(from, to string) bool {
	for _, allowed := range OrderStatusTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// OrderItem is an immutable snapshot of a purchased line. Prices and names are
// copied at checkout so the order is unaffected by later product edits.
type OrderItem struct {
	ProductID   string `json:"productId" bson:"productId"`
	VariantID   string `json:"variantId" bson:"variantId"`
	Slug        string `json:"slug" bson:"slug"`
	Name        string `json:"name" bson:"name"`
	VariantName string `json:"variantName" bson:"variantName"`
	Image       string `json:"image" bson:"image"`
	Price       int    `json:"price" bson:"price"`
	Quantity    int    `json:"quantity" bson:"quantity"`
	LineTotal   int    `json:"lineTotal" bson:"lineTotal"`
}

// Payment status values.
const (
	PaymentUnpaid = "unpaid"
	PaymentPaid   = "paid"
	PaymentFailed = "failed"
)

// Shipment holds the chosen courier and, once dispatched, the tracking number.
type Shipment struct {
	Courier        string `json:"courier" bson:"courier"`
	Service        string `json:"service" bson:"service"`
	ETA            string `json:"eta" bson:"eta"`
	TrackingNumber string `json:"trackingNumber" bson:"trackingNumber"`
}

// Payment records how the order is/was paid. Provider is "manual" until a real
// gateway is wired; Reference links to the gateway transaction.
type Payment struct {
	Provider  string     `json:"provider" bson:"provider"`
	Status    string     `json:"status" bson:"status"`
	Reference string     `json:"reference" bson:"reference"`
	PaidAt    *time.Time `json:"paidAt,omitempty" bson:"paidAt,omitempty"`
}

// ShippingAddress is captured at checkout (no separate address book yet).
type ShippingAddress struct {
	FullName   string `json:"fullName" bson:"fullName"`
	Phone      string `json:"phone" bson:"phone"`
	Address    string `json:"address" bson:"address"`
	Province   string `json:"province" bson:"province"`
	City       string `json:"city" bson:"city"`
	District   string `json:"district" bson:"district"`
	PostalCode string `json:"postalCode" bson:"postalCode"`
	Notes      string `json:"notes" bson:"notes"`
}

type Order struct {
	ID            string          `json:"id" bson:"_id"`
	OrderNumber   string          `json:"orderNumber" bson:"orderNumber"`
	UserID        string          `json:"userId" bson:"userId"`
	Items         []OrderItem     `json:"items" bson:"items"`
	Address       ShippingAddress `json:"address" bson:"address"`
	Status        string          `json:"status" bson:"status"`
	Subtotal      int             `json:"subtotal" bson:"subtotal"`
	Discount      int             `json:"discount" bson:"discount"`
	CouponCode    string          `json:"couponCode" bson:"couponCode"`
	ShippingCost  int             `json:"shippingCost" bson:"shippingCost"`
	Total         int             `json:"total" bson:"total"`
	PaymentMethod string          `json:"paymentMethod" bson:"paymentMethod"`
	Shipment      Shipment        `json:"shipment" bson:"shipment"`
	Payment       Payment         `json:"payment" bson:"payment"`
	Currency      string          `json:"currency" bson:"currency"`
	CreatedAt     time.Time       `json:"createdAt" bson:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt" bson:"updatedAt"`
}

// OrderFilter drives list queries. An empty UserID lists across all users (admin
// view); a set UserID scopes to one customer's history.
type OrderFilter struct {
	UserID string
	Status string
	Limit  int
	Offset int
}

type OrderRepository interface {
	Create(ctx context.Context, o *Order) error
	GetByID(ctx context.Context, id string) (*Order, error)
	List(ctx context.Context, f OrderFilter) ([]Order, int, error)
	Update(ctx context.Context, o *Order) error
}
