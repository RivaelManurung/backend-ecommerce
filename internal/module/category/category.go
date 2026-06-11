// Package category implements admin category CRUD with slug uniqueness and a
// referential-integrity guard on delete.
package category

import (
	"context"
	"errors"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/slugger"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// --- DTO ---

type Request struct {
	Name        string `json:"name" binding:"required,min=2,max=80"`
	Description string `json:"description" binding:"max=1000"`
	Status      string `json:"status" binding:"omitempty,oneof=active inactive"`
	SortOrder   int    `json:"sortOrder" binding:"gte=0"`
}

// --- Service ---

type Service struct {
	repo     domain.CategoryRepository
	products domain.ProductRepository
	audit    *auditlog.Service
}

func NewService(repo domain.CategoryRepository, products domain.ProductRepository, audit *auditlog.Service) *Service {
	return &Service{repo: repo, products: products, audit: audit}
}

func (s *Service) List(ctx context.Context, f domain.CategoryFilter) ([]domain.Category, int, error) {
	return s.repo.List(ctx, f)
}

func (s *Service) Get(ctx context.Context, idv string) (*domain.Category, error) {
	c, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return nil, notFound(err)
	}
	return c, nil
}

func (s *Service) Create(ctx context.Context, actor domain.Actor, req Request) (*domain.Category, error) {
	now := time.Now().UTC()
	status := req.Status
	if status == "" {
		status = domain.CategoryActive
	}
	slug := slugger.Unique(req.Name, func(candidate string) bool {
		exists, _ := s.repo.SlugExists(ctx, candidate, "")
		return exists
	})
	c := &domain.Category{
		ID: id.New(), Name: req.Name, Slug: slug, Description: req.Description,
		Status: status, SortOrder: req.SortOrder, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, apperror.Internal("Failed to create category")
	}
	s.audit.Record(ctx, actor, domain.ActionCreate, "category", c.ID, "Created category "+c.Name)
	return c, nil
}

func (s *Service) Update(ctx context.Context, actor domain.Actor, idv string, req Request) (*domain.Category, error) {
	c, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return nil, notFound(err)
	}
	if req.Name != c.Name {
		c.Slug = slugger.Unique(req.Name, func(candidate string) bool {
			exists, _ := s.repo.SlugExists(ctx, candidate, c.ID)
			return exists
		})
	}
	c.Name = req.Name
	c.Description = req.Description
	if req.Status != "" {
		c.Status = req.Status
	}
	c.SortOrder = req.SortOrder
	c.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, c); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "category", c.ID, "Updated category "+c.Name)
	return c, nil
}

func (s *Service) Delete(ctx context.Context, actor domain.Actor, idv string) error {
	c, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return notFound(err)
	}
	count, err := s.products.CountByCategory(ctx, idv)
	if err != nil {
		return apperror.Internal("Failed to check category usage")
	}
	if count > 0 {
		return apperror.Conflict("Cannot delete a category that still has products. Reassign or remove them first.")
	}
	if err := s.repo.Delete(ctx, idv); err != nil {
		return notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionDelete, "category", idv, "Deleted category "+c.Name)
	return nil
}

func notFound(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return apperror.NotFound("Category not found")
	}
	return apperror.Internal("Unexpected error")
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "sortOrder")
	f := domain.CategoryFilter{
		Search: q.Search, Status: c.Query("status"), Sort: q.Sort, Order: q.Order,
		Limit: q.Limit, Offset: q.Offset(),
	}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Get(c *gin.Context) {
	cat, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, cat)
}

func (h *Handler) Create(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	cat, err := h.svc.Create(c.Request.Context(), middleware.ActorFrom(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, cat)
}

func (h *Handler) Update(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	cat, err := h.svc.Update(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, cat)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), middleware.ActorFrom(c), c.Param("id")); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "Category deleted"})
}

// Register mounts category routes on the admin group.
func (h *Handler) Register(admin *gin.RouterGroup) {
	g := admin.Group("/categories")
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)
}
