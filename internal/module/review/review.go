// Package review implements product reviews: customers submit (pending), the
// storefront shows approved reviews + average rating, and admins moderate.
package review

import (
	"context"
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

// --- DTOs ---

type CreateRequest struct {
	Rating  int    `json:"rating" binding:"required,gte=1,lte=5"`
	Comment string `json:"comment" binding:"required,min=3,max=1000"`
}

type ModerateRequest struct {
	Status string `json:"status" binding:"required,oneof=approved rejected pending"`
}

// Summary is the aggregate shown on the storefront.
type Summary struct {
	Average float64         `json:"average"`
	Count   int             `json:"count"`
	Reviews []domain.Review `json:"reviews"`
}

// --- Service ---

type Service struct {
	reviews  domain.ReviewRepository
	products domain.ProductRepository
	audit    *auditlog.Service
}

func NewService(reviews domain.ReviewRepository, products domain.ProductRepository, audit *auditlog.Service) *Service {
	return &Service{reviews: reviews, products: products, audit: audit}
}

// Create stores a pending review by an authenticated customer.
func (s *Service) Create(ctx context.Context, user *domain.User, productID string, req CreateRequest) (*domain.Review, error) {
	if _, err := s.products.GetByID(ctx, productID); err != nil {
		return nil, apperror.NotFound("Product not found")
	}
	now := time.Now().UTC()
	name := strings.TrimSpace(user.Name)
	if name == "" {
		name = "Pelanggan"
	}
	rv := &domain.Review{
		ID: id.New(), ProductID: productID, UserID: user.ID, AuthorName: name,
		Rating: req.Rating, Comment: strings.TrimSpace(req.Comment),
		Status: domain.ReviewPending, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.reviews.Create(ctx, rv); err != nil {
		return nil, apperror.Internal("Failed to submit review")
	}
	return rv, nil
}

// PublicSummary returns approved reviews + average for a product (by slug).
func (s *Service) PublicSummary(ctx context.Context, slug string) (*Summary, error) {
	p, err := s.products.GetBySlug(ctx, slug)
	if err != nil {
		return nil, apperror.NotFound("Product not found")
	}
	list, total, err := s.reviews.List(ctx, domain.ReviewFilter{ProductID: p.ID, Status: domain.ReviewApproved, Limit: 50})
	if err != nil {
		return nil, apperror.Internal("Failed to load reviews")
	}
	sum := 0
	for i := range list {
		sum += list[i].Rating
	}
	avg := 0.0
	if total > 0 {
		avg = float64(sum) / float64(total)
	}
	return &Summary{Average: avg, Count: total, Reviews: list}, nil
}

func (s *Service) AdminList(ctx context.Context, f domain.ReviewFilter) ([]domain.Review, int, error) {
	return s.reviews.List(ctx, f)
}

func (s *Service) Moderate(ctx context.Context, actor domain.Actor, id, status string) (*domain.Review, error) {
	rv, err := s.reviews.GetByID(ctx, id)
	if err != nil {
		return nil, apperror.NotFound("Review not found")
	}
	rv.Status = status
	rv.UpdatedAt = time.Now().UTC()
	if err := s.reviews.Update(ctx, rv); err != nil {
		return nil, apperror.Internal("Failed to update review")
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "review", rv.ID, "Review "+status)
	return rv, nil
}

func (s *Service) Delete(ctx context.Context, actor domain.Actor, id string) error {
	if err := s.reviews.Delete(ctx, id); err != nil {
		return apperror.NotFound("Review not found")
	}
	s.audit.Record(ctx, actor, domain.ActionDelete, "review", id, "Deleted review")
	return nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Create(c *gin.Context) {
	var req CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	user := middleware.CurrentUser(c)
	rv, err := h.svc.Create(c.Request.Context(), user, c.Param("productId"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, rv)
}

func (h *Handler) PublicList(c *gin.Context) {
	sum, err := h.svc.PublicSummary(c.Request.Context(), c.Param("slug"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, sum)
}

func (h *Handler) AdminList(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	items, total, err := h.svc.AdminList(c.Request.Context(), domain.ReviewFilter{
		Status: c.Query("status"), ProductID: c.Query("productId"), Limit: q.Limit, Offset: q.Offset(),
	})
	if err != nil {
		response.Fail(c, apperror.Internal("Failed to load reviews"))
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Moderate(c *gin.Context) {
	var req ModerateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	rv, err := h.svc.Moderate(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req.Status)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, rv)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), middleware.ActorFrom(c), c.Param("id")); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "Review deleted"})
}

// RegisterPublic mounts the approved-reviews listing on the public group.
func (h *Handler) RegisterPublic(public *gin.RouterGroup) {
	public.GET("/products/:slug/reviews", h.PublicList)
}

// RegisterAccount mounts review submission on the authenticated group.
func (h *Handler) RegisterAccount(authed *gin.RouterGroup) {
	authed.POST("/products/:productId/reviews", h.Create)
}

// RegisterAdmin mounts moderation on the admin group.
func (h *Handler) RegisterAdmin(admin *gin.RouterGroup) {
	g := admin.Group("/reviews")
	g.GET("", h.AdminList)
	g.PATCH("/:id/status", h.Moderate)
	g.DELETE("/:id", h.Delete)
}
