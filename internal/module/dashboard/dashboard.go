// Package dashboard aggregates summary statistics for the admin home.
package dashboard

import (
	"context"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type Stats struct {
	Products        domain.StatusCounts `json:"products"`
	Categories      int                 `json:"categories"`
	InquiriesNew    int                 `json:"inquiriesNew"`
	RecentInquiries []domain.Inquiry    `json:"recentInquiries"`
	RecentAudit     []domain.AuditLog   `json:"recentAudit"`
}

type Service struct{ store domain.Store }

func NewService(store domain.Store) *Service { return &Service{store: store} }

func (s *Service) Stats(ctx context.Context) (*Stats, error) {
	products, err := s.store.Products().StatusCounts(ctx)
	if err != nil {
		return nil, apperror.Internal("Failed to load product stats")
	}
	categories, err := s.store.Categories().Count(ctx)
	if err != nil {
		return nil, apperror.Internal("Failed to load category count")
	}
	newCount, err := s.store.Inquiries().CountByStatus(ctx, domain.InquiryNew)
	if err != nil {
		return nil, apperror.Internal("Failed to load inquiry count")
	}
	recentInq, _, err := s.store.Inquiries().List(ctx, domain.InquiryFilter{Limit: 5, Offset: 0, Order: "desc"})
	if err != nil {
		return nil, apperror.Internal("Failed to load recent inquiries")
	}
	recentAudit, _, err := s.store.AuditLogs().List(ctx, domain.AuditFilter{Limit: 8, Offset: 0})
	if err != nil {
		return nil, apperror.Internal("Failed to load recent audit logs")
	}
	return &Stats{
		Products: products, Categories: categories, InquiriesNew: newCount,
		RecentInquiries: recentInq, RecentAudit: recentAudit,
	}, nil
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Stats(c *gin.Context) {
	stats, err := h.svc.Stats(c.Request.Context())
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, stats)
}

func (h *Handler) Register(admin *gin.RouterGroup) {
	admin.GET("/dashboard/stats", h.Stats)
}
