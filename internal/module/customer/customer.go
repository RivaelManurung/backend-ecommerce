// Package customer implements the super-admin customer-management surface:
// list customers, a 360° profile (account + order history + lifetime stats +
// activity timeline), and block/unblock. It only ever touches customer-role
// accounts; admin accounts are managed by the admin-users module.
package customer

import (
	"context"
	"strconv"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// --- DTOs ---

type StatusRequest struct {
	Active bool `json:"active"`
}

// Stats summarises a customer's purchasing history.
type Stats struct {
	OrderCount  int        `json:"orderCount"`
	PaidOrders  int        `json:"paidOrders"`
	TotalSpent  int        `json:"totalSpent"` // sum of paid orders' totals
	LastOrderAt *time.Time `json:"lastOrderAt,omitempty"`
}

// Profile is the 360° view returned for a single customer.
type Profile struct {
	User     *domain.User      `json:"user"`
	Stats    Stats             `json:"stats"`
	Orders   []domain.Order    `json:"orders"`
	Activity []domain.AuditLog `json:"activity"`
}

// --- Service ---

type Service struct {
	store domain.Store
	audit *auditlog.Service
}

func NewService(store domain.Store, audit *auditlog.Service) *Service {
	return &Service{store: store, audit: audit}
}

func (s *Service) List(ctx context.Context, f domain.UserListFilter) ([]domain.User, int, error) {
	f.Role = domain.RoleCustomer // never expose admin accounts here
	users, total, err := s.store.Users().List(ctx, f)
	if err != nil {
		return nil, 0, apperror.Internal("Failed to load customers")
	}
	return users, total, nil
}

func (s *Service) Profile(ctx context.Context, id string) (*Profile, error) {
	user, err := s.store.Users().GetByID(ctx, id)
	if err != nil || user.Role != domain.RoleCustomer {
		return nil, apperror.NotFound("Customer not found")
	}
	orders, _, err := s.store.Orders().List(ctx, domain.OrderFilter{UserID: id, Limit: 100})
	if err != nil {
		return nil, apperror.Internal("Failed to load orders")
	}
	activity, _, err := s.store.AuditLogs().List(ctx, domain.AuditFilter{ActorID: id, Limit: 30})
	if err != nil {
		return nil, apperror.Internal("Failed to load activity")
	}

	stats := Stats{OrderCount: len(orders)}
	for i := range orders {
		o := &orders[i]
		if stats.LastOrderAt == nil {
			stats.LastOrderAt = &o.CreatedAt
		}
		if o.Payment.Status == domain.PaymentPaid {
			stats.PaidOrders++
			stats.TotalSpent += o.Total
		}
	}
	return &Profile{User: user, Stats: stats, Orders: orders, Activity: activity}, nil
}

// SetStatus blocks (active=false) or reactivates (active=true) a customer. Only
// customer accounts can be toggled here.
func (s *Service) SetStatus(ctx context.Context, actor domain.Actor, id string, active bool) (*domain.User, error) {
	user, err := s.store.Users().GetByID(ctx, id)
	if err != nil || user.Role != domain.RoleCustomer {
		return nil, apperror.NotFound("Customer not found")
	}
	if user.Active == active {
		return user, nil
	}
	user.Active = active
	user.UpdatedAt = time.Now().UTC()
	if err := s.store.Users().Update(ctx, user); err != nil {
		return nil, apperror.Internal("Failed to update customer")
	}
	verb := "Blocked"
	if active {
		verb = "Unblocked"
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "customer", user.ID, verb+" customer "+user.Email)
	return user, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	f := domain.UserListFilter{Search: q.Search, Limit: q.Limit, Offset: q.Offset()}
	// status=active|blocked → tri-state Active filter.
	switch c.Query("status") {
	case "active":
		v := true
		f.Active = &v
	case "blocked":
		v := false
		f.Active = &v
	}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Get(c *gin.Context) {
	profile, err := h.svc.Profile(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, profile)
}

func (h *Handler) SetStatus(c *gin.Context) {
	var req StatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// `active` is a plain bool; tolerate an empty body by reading the query.
		if q := c.Query("active"); q != "" {
			req.Active, _ = strconv.ParseBool(q)
		}
	}
	user, err := h.svc.SetStatus(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req.Active)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, user)
}

// Register mounts customer routes on the admin group. Blocking is restricted to
// super_admin via an extra role guard on the status route.
func (h *Handler) Register(admin *gin.RouterGroup) {
	g := admin.Group("/customers")
	g.GET("", h.List)
	g.GET("/:id", h.Get)
	g.PATCH("/:id/status", middleware.RequireRole(domain.RoleSuperAdmin), h.SetStatus)
}
