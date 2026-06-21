// Package order implements checkout (turning a cart into an immutable order with
// a price snapshot, stock decrement, and cart clearing), customer order history,
// and admin order status management.
package order

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/module/coupon"
	"e-katalog/backend/internal/module/shipping"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// --- DTOs ---

type AddressInput struct {
	FullName   string `json:"fullName" binding:"required,min=2,max=120"`
	Phone      string `json:"phone" binding:"required,min=6,max=30"`
	Address    string `json:"address" binding:"required,min=5,max=500"`
	Province   string `json:"province" binding:"max=120"`
	City       string `json:"city" binding:"required,max=120"`
	District   string `json:"district" binding:"max=120"`
	PostalCode string `json:"postalCode" binding:"max=12"`
	Notes      string `json:"notes" binding:"max=500"`
}

type CheckoutRequest struct {
	Address       AddressInput `json:"address" binding:"required"`
	Courier       string       `json:"courier" binding:"required"`
	Service       string       `json:"service" binding:"required"`
	CouponCode    string       `json:"couponCode" binding:"omitempty,max=40"`
	PaymentMethod string       `json:"paymentMethod" binding:"omitempty,oneof=bank ewallet cod"`
}

type StatusRequest struct {
	Status string `json:"status" binding:"required,oneof=pending paid processing shipped delivered completed cancelled"`
}

// --- Service ---

type Service struct {
	orders   domain.OrderRepository
	carts    domain.CartRepository
	products domain.ProductRepository
	coupons  domain.CouponRepository
	shipping *shipping.Service
	audit    *auditlog.Service
}

func NewService(orders domain.OrderRepository, carts domain.CartRepository, products domain.ProductRepository, coupons domain.CouponRepository, ship *shipping.Service, audit *auditlog.Service) *Service {
	return &Service{orders: orders, carts: carts, products: products, coupons: coupons, shipping: ship, audit: audit}
}

// Checkout converts the user's cart into an order. It re-validates availability,
// snapshots prices, decrements stock, and clears the cart. Returns 409 when the
// cart is empty or any line can no longer be fulfilled.
func (s *Service) Checkout(ctx context.Context, userID string, req CheckoutRequest) (*domain.Order, error) {
	cart, err := s.carts.Get(ctx, userID)
	if err != nil || cart == nil || len(cart.Items) == 0 {
		return nil, apperror.Conflict("Your cart is empty")
	}

	// Validate every line and snapshot it, caching each product so we can apply
	// stock decrements once per product after all lines pass.
	cache := map[string]*domain.Product{}
	items := make([]domain.OrderItem, 0, len(cart.Items))
	subtotal := 0
	weight := 0
	for _, ci := range cart.Items {
		prod := cache[ci.ProductID]
		if prod == nil {
			p, perr := s.products.GetByID(ctx, ci.ProductID)
			if perr != nil {
				return nil, apperror.Conflict("A product in your cart is no longer available")
			}
			cache[ci.ProductID] = p
			prod = p
		}
		if prod.Status != domain.ProductPublished {
			return nil, apperror.Conflict(fmt.Sprintf("%q is no longer available", prod.Name))
		}
		vi := variantIndex(prod, ci.VariantID)
		if vi < 0 {
			return nil, apperror.Conflict(fmt.Sprintf("An option for %q is no longer available", prod.Name))
		}
		variant := &prod.Variants[vi]
		if ci.Quantity > variant.Stock {
			return nil, apperror.Conflict(fmt.Sprintf("Not enough stock for %q (%s): %d left", prod.Name, variant.Name, variant.Stock))
		}
		price := variant.Price
		if price == 0 {
			price = prod.BasePrice
		}
		lineTotal := price * ci.Quantity
		subtotal += lineTotal
		unitWeight := variant.Weight
		if unitWeight <= 0 {
			unitWeight = 500 // default grams per unit
		}
		weight += unitWeight * ci.Quantity
		items = append(items, domain.OrderItem{
			ProductID: prod.ID, VariantID: variant.ID, Slug: prod.Slug, Name: prod.Name,
			VariantName: variant.Name, Image: primaryImage(prod), Price: price,
			Quantity: ci.Quantity, LineTotal: lineTotal,
		})
		// Stage the decrement on the cached product.
		variant.Stock -= ci.Quantity
	}

	// Apply a coupon if one was supplied; the discount is recomputed server-side.
	discount := 0
	couponCode := ""
	var appliedCoupon *domain.Coupon
	if strings.TrimSpace(req.CouponCode) != "" {
		c, err := s.coupons.GetByCode(ctx, strings.ToUpper(strings.TrimSpace(req.CouponCode)))
		if err != nil {
			return nil, apperror.Validation("Coupon not found", nil)
		}
		d, evalErr := coupon.Evaluate(c, subtotal, time.Now().UTC())
		if evalErr != nil {
			return nil, evalErr
		}
		discount = d
		couponCode = c.Code
		appliedCoupon = c
	}

	// Resolve ongkir server-side; never trust a client-supplied cost.
	rate, ok := s.shipping.Rate(req.Courier, req.Service, req.Address.Province, weight)
	if !ok {
		return nil, apperror.Validation("Unknown courier/service selection", nil)
	}

	now := time.Now().UTC()
	oid := id.New()
	paymentMethod := req.PaymentMethod
	if paymentMethod == "" {
		paymentMethod = "bank"
	}
	order := &domain.Order{
		ID:            oid,
		OrderNumber:   orderNumber(oid, now),
		UserID:        userID,
		Items:         items,
		Address:       domain.ShippingAddress(req.Address),
		Status:        domain.OrderPending,
		Subtotal:      subtotal,
		Discount:      discount,
		CouponCode:    couponCode,
		ShippingCost:  rate.Cost,
		Total:         subtotal - discount + rate.Cost,
		PaymentMethod: paymentMethod,
		Shipment:      domain.Shipment{Courier: rate.Courier, Service: rate.Service, ETA: rate.ETA},
		Payment:       domain.Payment{Provider: "manual", Status: domain.PaymentUnpaid, Reference: oid},
		Currency:      "IDR",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.orders.Create(ctx, order); err != nil {
		return nil, apperror.Internal("Failed to place order")
	}

	// Persist stock decrements (best-effort: the order is already recorded).
	for _, prod := range cache {
		prod.UpdatedAt = now
		_ = s.products.Update(ctx, prod)
	}
	// Count the coupon redemption.
	if appliedCoupon != nil {
		appliedCoupon.UsedCount++
		appliedCoupon.UpdatedAt = now
		_ = s.coupons.Update(ctx, appliedCoupon)
	}
	_ = s.carts.Delete(ctx, userID)

	s.audit.Record(ctx, domain.Actor{ID: userID}, domain.ActionCreate, "order", order.ID, "Placed order "+order.OrderNumber)
	return order, nil
}

func (s *Service) ListMine(ctx context.Context, userID string, f domain.OrderFilter) ([]domain.Order, int, error) {
	f.UserID = userID
	return s.orders.List(ctx, f)
}

func (s *Service) GetMine(ctx context.Context, userID, orderID string) (*domain.Order, error) {
	o, err := s.orders.GetByID(ctx, orderID)
	if err != nil || o.UserID != userID {
		// Don't reveal whether the order exists for another user.
		return nil, apperror.NotFound("Order not found")
	}
	return o, nil
}

func (s *Service) ListAll(ctx context.Context, f domain.OrderFilter) ([]domain.Order, int, error) {
	return s.orders.List(ctx, f)
}

// GetAny returns any order by ID (admin scope, no ownership check).
func (s *Service) GetAny(ctx context.Context, orderID string) (*domain.Order, error) {
	o, err := s.orders.GetByID(ctx, orderID)
	if err != nil {
		return nil, apperror.NotFound("Order not found")
	}
	return o, nil
}

func (s *Service) UpdateStatus(ctx context.Context, actor domain.Actor, orderID, status string) (*domain.Order, error) {
	o, err := s.orders.GetByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, apperror.NotFound("Order not found")
		}
		return nil, apperror.Internal("Failed to load order")
	}
	if o.Status == status {
		return o, nil
	}
	if !domain.CanTransitionOrder(o.Status, status) {
		return nil, apperror.Validation(fmt.Sprintf("Cannot change status from %s to %s", o.Status, status), nil)
	}
	o.Status = status
	o.UpdatedAt = time.Now().UTC()
	if err := s.orders.Update(ctx, o); err != nil {
		return nil, apperror.Internal("Failed to update order")
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "order", o.ID, "Order "+o.OrderNumber+" → "+status)
	return o, nil
}

// MarkPaid records a confirmed payment (called by the payment webhook). It is
// idempotent and advances a pending order to paid.
func (s *Service) MarkPaid(ctx context.Context, reference string) (*domain.Order, error) {
	o, err := s.orders.GetByID(ctx, reference)
	if err != nil {
		return nil, apperror.NotFound("Order not found")
	}
	if o.Payment.Status == domain.PaymentPaid {
		return o, nil // already settled
	}
	now := time.Now().UTC()
	o.Payment.Status = domain.PaymentPaid
	o.Payment.PaidAt = &now
	if o.Status == domain.OrderPending {
		o.Status = domain.OrderPaid
	}
	o.UpdatedAt = now
	if err := s.orders.Update(ctx, o); err != nil {
		return nil, apperror.Internal("Failed to update order")
	}
	s.audit.Record(ctx, domain.Actor{ID: o.UserID}, domain.ActionStatusChange, "order", o.ID, "Payment confirmed for "+o.OrderNumber)
	return o, nil
}

// ShipmentInput updates courier details and the tracking number (admin).
type ShipmentInput struct {
	Courier        string `json:"courier" binding:"max=60"`
	Service        string `json:"service" binding:"max=60"`
	TrackingNumber string `json:"trackingNumber" binding:"required,max=80"`
}

// UpdateShipment sets the AWB/courier. Adding a tracking number to a paid or
// processing order automatically advances it to "shipped".
func (s *Service) UpdateShipment(ctx context.Context, actor domain.Actor, orderID string, in ShipmentInput) (*domain.Order, error) {
	o, err := s.orders.GetByID(ctx, orderID)
	if err != nil {
		return nil, apperror.NotFound("Order not found")
	}
	if in.Courier != "" {
		o.Shipment.Courier = in.Courier
	}
	if in.Service != "" {
		o.Shipment.Service = in.Service
	}
	o.Shipment.TrackingNumber = in.TrackingNumber
	if o.Status == domain.OrderPaid || o.Status == domain.OrderProcessing {
		o.Status = domain.OrderShipped
	}
	o.UpdatedAt = time.Now().UTC()
	if err := s.orders.Update(ctx, o); err != nil {
		return nil, apperror.Internal("Failed to update shipment")
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "order", o.ID, "Shipment updated for "+o.OrderNumber+" (AWB "+in.TrackingNumber+")")
	return o, nil
}

// TrackingEvent is one step in the fulfilment timeline.
type TrackingEvent struct {
	Status string `json:"status"`
	Label  string `json:"label"`
	Done   bool   `json:"done"`
}

type TrackingView struct {
	OrderNumber    string          `json:"orderNumber"`
	Status         string          `json:"status"`
	Courier        string          `json:"courier"`
	Service        string          `json:"service"`
	ETA            string          `json:"eta"`
	TrackingNumber string          `json:"trackingNumber"`
	Events         []TrackingEvent `json:"events"`
}

var trackingSteps = []struct{ status, label string }{
	{domain.OrderPending, "Menunggu Pembayaran"},
	{domain.OrderPaid, "Pembayaran Diterima"},
	{domain.OrderProcessing, "Pesanan Diproses"},
	{domain.OrderShipped, "Dalam Pengiriman"},
	{domain.OrderDelivered, "Tiba di Tujuan"},
	{domain.OrderCompleted, "Selesai"},
}

// Tracking returns the fulfilment timeline for the owner's order. Cancelled
// orders report a single cancelled step.
func (s *Service) Tracking(ctx context.Context, userID, orderID string) (*TrackingView, error) {
	o, err := s.GetMine(ctx, userID, orderID)
	if err != nil {
		return nil, err
	}
	view := &TrackingView{
		OrderNumber: o.OrderNumber, Status: o.Status,
		Courier: o.Shipment.Courier, Service: o.Shipment.Service,
		ETA: o.Shipment.ETA, TrackingNumber: o.Shipment.TrackingNumber,
	}
	if o.Status == domain.OrderCancelled {
		view.Events = []TrackingEvent{{Status: domain.OrderCancelled, Label: "Dibatalkan", Done: true}}
		return view, nil
	}
	currentIdx := 0
	for i, step := range trackingSteps {
		if step.status == o.Status {
			currentIdx = i
		}
	}
	for i, step := range trackingSteps {
		view.Events = append(view.Events, TrackingEvent{Status: step.status, Label: step.label, Done: i <= currentIdx})
	}
	return view, nil
}

// --- helpers ---

func variantIndex(p *domain.Product, variantID string) int {
	for i := range p.Variants {
		if p.Variants[i].ID == variantID {
			return i
		}
	}
	return -1
}

func primaryImage(p *domain.Product) string {
	for _, img := range p.Images {
		if img.IsPrimary {
			return img.URL
		}
	}
	if len(p.Images) > 0 {
		return p.Images[0].URL
	}
	return ""
}

func orderNumber(oid string, now time.Time) string {
	short := oid
	if len(short) > 6 {
		short = short[:6]
	}
	return "EK-" + now.Format("20060102") + "-" + strings.ToUpper(short)
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Checkout(c *gin.Context) {
	var req CheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	o, err := h.svc.Checkout(c.Request.Context(), userID(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, o)
}

func (h *Handler) ListMine(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	items, total, err := h.svc.ListMine(c.Request.Context(), userID(c), domain.OrderFilter{
		Status: c.Query("status"), Limit: q.Limit, Offset: q.Offset(),
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) GetMine(c *gin.Context) {
	o, err := h.svc.GetMine(c.Request.Context(), userID(c), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, o)
}

func (h *Handler) Tracking(c *gin.Context) {
	view, err := h.svc.Tracking(c.Request.Context(), userID(c), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, view)
}

func (h *Handler) AdminGet(c *gin.Context) {
	o, err := h.svc.GetAny(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, o)
}

func (h *Handler) AdminUpdateShipment(c *gin.Context) {
	var req ShipmentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	o, err := h.svc.UpdateShipment(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, o)
}

func (h *Handler) AdminList(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	items, total, err := h.svc.ListAll(c.Request.Context(), domain.OrderFilter{
		Status: c.Query("status"), Limit: q.Limit, Offset: q.Offset(),
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) AdminUpdateStatus(c *gin.Context) {
	var req StatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	o, err := h.svc.UpdateStatus(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req.Status)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, o)
}

func userID(c *gin.Context) string {
	if u := middleware.CurrentUser(c); u != nil {
		return u.ID
	}
	return ""
}

// RegisterAccount mounts customer order routes on an authenticated group.
func (h *Handler) RegisterAccount(authed *gin.RouterGroup) {
	g := authed.Group("/orders")
	g.POST("", h.Checkout)
	g.GET("", h.ListMine)
	g.GET("/:id", h.GetMine)
	g.GET("/:id/tracking", h.Tracking)
}

// RegisterAdmin mounts admin order routes on the admin group.
func (h *Handler) RegisterAdmin(admin *gin.RouterGroup) {
	g := admin.Group("/orders")
	g.GET("", h.AdminList)
	g.GET("/:id", h.AdminGet)
	g.PATCH("/:id/status", h.AdminUpdateStatus)
	g.PATCH("/:id/shipment", h.AdminUpdateShipment)
}
