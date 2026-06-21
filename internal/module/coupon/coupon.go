// Package coupon implements admin coupon management and discount evaluation. The
// Evaluate helper is shared by the validate endpoint and order checkout so the
// discount is computed identically in both places (never trusting the client).
package coupon

import (
	"context"
	"errors"
	"strings"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// Evaluate validates a coupon against an order subtotal and returns the discount
// amount, or an error explaining why it doesn't apply.
func Evaluate(c *domain.Coupon, subtotal int, now time.Time) (int, error) {
	if c == nil || !c.Active {
		return 0, apperror.BadRequest("This coupon is not available")
	}
	if c.StartsAt != nil && now.Before(*c.StartsAt) {
		return 0, apperror.BadRequest("This coupon is not active yet")
	}
	if c.EndsAt != nil && now.After(*c.EndsAt) {
		return 0, apperror.BadRequest("This coupon has expired")
	}
	if c.UsageLimit > 0 && c.UsedCount >= c.UsageLimit {
		return 0, apperror.BadRequest("This coupon has reached its usage limit")
	}
	if subtotal < c.MinSpend {
		return 0, apperror.BadRequest("Minimum spend for this coupon is not met")
	}
	discount := 0
	switch c.Type {
	case domain.CouponPercent:
		discount = subtotal * c.Value / 100
		if c.MaxDiscount > 0 && discount > c.MaxDiscount {
			discount = c.MaxDiscount
		}
	case domain.CouponFixed:
		discount = c.Value
	}
	if discount > subtotal {
		discount = subtotal
	}
	if discount < 0 {
		discount = 0
	}
	return discount, nil
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
}

// --- DTOs ---

type Request struct {
	Code        string     `json:"code" binding:"required,min=3,max=40"`
	Type        string     `json:"type" binding:"required,oneof=percent fixed"`
	Value       int        `json:"value" binding:"required,gt=0"`
	MinSpend    int        `json:"minSpend" binding:"gte=0"`
	MaxDiscount int        `json:"maxDiscount" binding:"gte=0"`
	UsageLimit  int        `json:"usageLimit" binding:"gte=0"`
	Active      *bool      `json:"active"`
	StartsAt    *time.Time `json:"startsAt"`
	EndsAt      *time.Time `json:"endsAt"`
}

type ValidateRequest struct {
	Code     string `json:"code" binding:"required"`
	Subtotal int    `json:"subtotal" binding:"gte=0"`
}

// --- Service ---

type Service struct {
	repo  domain.CouponRepository
	audit *auditlog.Service
}

func NewService(repo domain.CouponRepository, audit *auditlog.Service) *Service {
	return &Service{repo: repo, audit: audit}
}

func (s *Service) List(ctx context.Context, f domain.CouponFilter) ([]domain.Coupon, int, error) {
	return s.repo.List(ctx, f)
}

func (s *Service) Get(ctx context.Context, id string) (*domain.Coupon, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, apperror.NotFound("Coupon not found")
	}
	return c, nil
}

func (s *Service) Create(ctx context.Context, actor domain.Actor, req Request) (*domain.Coupon, error) {
	code := normalizeCode(req.Code)
	if existing, err := s.repo.GetByCode(ctx, code); err == nil && existing != nil {
		return nil, apperror.Conflict("A coupon with this code already exists")
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, apperror.Internal("Failed to check coupon code")
	}
	if req.Type == domain.CouponPercent && req.Value > 100 {
		return nil, apperror.Validation("Percentage value cannot exceed 100", nil)
	}
	now := time.Now().UTC()
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	c := &domain.Coupon{
		ID: id.New(), Code: code, Type: req.Type, Value: req.Value, MinSpend: req.MinSpend,
		MaxDiscount: req.MaxDiscount, UsageLimit: req.UsageLimit, Active: active,
		StartsAt: req.StartsAt, EndsAt: req.EndsAt, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, apperror.Internal("Failed to create coupon")
	}
	s.audit.Record(ctx, actor, domain.ActionCreate, "coupon", c.ID, "Created coupon "+c.Code)
	return c, nil
}

func (s *Service) Update(ctx context.Context, actor domain.Actor, id string, req Request) (*domain.Coupon, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	code := normalizeCode(req.Code)
	if code != c.Code {
		if existing, err := s.repo.GetByCode(ctx, code); err == nil && existing != nil {
			return nil, apperror.Conflict("A coupon with this code already exists")
		}
	}
	if req.Type == domain.CouponPercent && req.Value > 100 {
		return nil, apperror.Validation("Percentage value cannot exceed 100", nil)
	}
	c.Code = code
	c.Type = req.Type
	c.Value = req.Value
	c.MinSpend = req.MinSpend
	c.MaxDiscount = req.MaxDiscount
	c.UsageLimit = req.UsageLimit
	if req.Active != nil {
		c.Active = *req.Active
	}
	c.StartsAt = req.StartsAt
	c.EndsAt = req.EndsAt
	c.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, c); err != nil {
		return nil, apperror.Internal("Failed to update coupon")
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "coupon", c.ID, "Updated coupon "+c.Code)
	return c, nil
}

func (s *Service) Delete(ctx context.Context, actor domain.Actor, id string) error {
	c, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return apperror.Internal("Failed to delete coupon")
	}
	s.audit.Record(ctx, actor, domain.ActionDelete, "coupon", id, "Deleted coupon "+c.Code)
	return nil
}

// ValidatePreview resolves a code + subtotal into a discount (no persistence).
func (s *Service) ValidatePreview(ctx context.Context, code string, subtotal int) (*domain.Coupon, int, error) {
	c, err := s.repo.GetByCode(ctx, normalizeCode(code))
	if err != nil {
		return nil, 0, apperror.NotFound("Coupon not found")
	}
	discount, err := Evaluate(c, subtotal, time.Now().UTC())
	if err != nil {
		return nil, 0, err
	}
	return c, discount, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	f := domain.CouponFilter{Search: q.Search, Limit: q.Limit, Offset: q.Offset()}
	switch c.Query("status") {
	case "active":
		v := true
		f.Active = &v
	case "inactive":
		v := false
		f.Active = &v
	}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, apperror.Internal("Failed to load coupons"))
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Get(c *gin.Context) {
	cp, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, cp)
}

func (h *Handler) Create(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	cp, err := h.svc.Create(c.Request.Context(), middleware.ActorFrom(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, cp)
}

func (h *Handler) Update(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	cp, err := h.svc.Update(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, cp)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), middleware.ActorFrom(c), c.Param("id")); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "Coupon deleted"})
}

// Validate is the customer-facing preview used at checkout.
func (h *Handler) Validate(c *gin.Context) {
	var req ValidateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	cp, discount, err := h.svc.ValidatePreview(c.Request.Context(), req.Code, req.Subtotal)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"code": cp.Code, "type": cp.Type, "value": cp.Value, "discount": discount})
}

// RegisterAdmin mounts coupon CRUD on the admin group.
func (h *Handler) RegisterAdmin(admin *gin.RouterGroup) {
	g := admin.Group("/coupons")
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)
}

// RegisterAccount mounts the validate endpoint on the authenticated group.
func (h *Handler) RegisterAccount(authed *gin.RouterGroup) {
	authed.POST("/coupons/validate", h.Validate)
}
