// Package inquiry handles public inquiry submission and admin triage.
package inquiry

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
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// --- DTOs ---

type SubmitRequest struct {
	Name      string `json:"name" binding:"required,min=2,max=120"`
	Email     string `json:"email" binding:"required,email"`
	Phone     string `json:"phone" binding:"max=40"`
	ProductID string `json:"productId" binding:"max=40"`
	Message   string `json:"message" binding:"required,min=5,max=2000"`
}

type StatusRequest struct {
	Status string `json:"status" binding:"required,oneof=new contacted closed"`
}

// statusRank enforces a forward-only workflow: new(0) → contacted(1) → closed(2).
var statusRank = map[string]int{domain.InquiryNew: 0, domain.InquiryContacted: 1, domain.InquiryClosed: 2}

// --- Service ---

type Service struct {
	repo  domain.InquiryRepository
	audit *auditlog.Service
}

func NewService(repo domain.InquiryRepository, audit *auditlog.Service) *Service {
	return &Service{repo: repo, audit: audit}
}

func (s *Service) Submit(ctx context.Context, req SubmitRequest) (*domain.Inquiry, error) {
	now := time.Now().UTC()
	inq := &domain.Inquiry{
		ID: id.New(), Name: req.Name, Email: req.Email, Phone: req.Phone,
		ProductID: req.ProductID, Message: req.Message, Status: domain.InquiryNew,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, inq); err != nil {
		return nil, apperror.Internal("Failed to submit inquiry")
	}
	return inq, nil
}

func (s *Service) List(ctx context.Context, f domain.InquiryFilter) ([]domain.Inquiry, int, error) {
	return s.repo.List(ctx, f)
}

func (s *Service) UpdateStatus(ctx context.Context, actor domain.Actor, idv, status string) (*domain.Inquiry, error) {
	inq, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, apperror.NotFound("Inquiry not found")
		}
		return nil, apperror.Internal("Unexpected error")
	}
	if statusRank[status] < statusRank[inq.Status] {
		return nil, apperror.Validation("Invalid status transition", map[string]string{
			"status": "Inquiry status can only move forward",
		})
	}
	inq.Status = status
	inq.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, inq); err != nil {
		return nil, apperror.Internal("Failed to update inquiry")
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "inquiry", inq.ID, "Inquiry marked "+status)
	return inq, nil
}

// --- Handler (admin) ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	f := domain.InquiryFilter{Status: c.Query("status"), Order: q.Order, Limit: q.Limit, Offset: q.Offset()}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) UpdateStatus(c *gin.Context) {
	var req StatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	inq, err := h.svc.UpdateStatus(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req.Status)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, inq)
}

// Register mounts admin inquiry routes.
func (h *Handler) Register(admin *gin.RouterGroup) {
	g := admin.Group("/inquiries")
	g.GET("", h.List)
	g.PATCH("/:id/status", h.UpdateStatus)
}
