// Package auditlog records and lists admin mutations.
package auditlog

import (
	"context"
	"log"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// Service records and queries audit entries. Recording is best-effort and
// never blocks the originating request.
type Service struct {
	repo domain.AuditLogRepository
}

func NewService(repo domain.AuditLogRepository) *Service { return &Service{repo: repo} }

// Record writes an audit entry, logging (but swallowing) any failure.
func (s *Service) Record(ctx context.Context, actor domain.Actor, action, entity, entityID, summary string) {
	entry := &domain.AuditLog{
		ID:         id.New(),
		ActorID:    actor.ID,
		ActorEmail: actor.Email,
		Action:     action,
		Entity:     entity,
		EntityID:   entityID,
		Summary:    summary,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.repo.Create(ctx, entry); err != nil {
		log.Printf("auditlog: failed to record %s/%s: %v", entity, action, err)
	}
}

func (s *Service) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	return s.repo.List(ctx, f)
}

// Handler exposes the audit list endpoint.
type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	f := domain.AuditFilter{
		Action:  c.Query("action"),
		Entity:  c.Query("entity"),
		ActorID: c.Query("actorId"),
		Limit:   q.Limit,
		Offset:  q.Offset(),
	}
	// Date filters accept YYYY-MM-DD; `to` is treated as inclusive (end of day).
	if v := c.Query("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.From = &t
		}
	}
	if v := c.Query("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			end := t.AddDate(0, 0, 1)
			f.To = &end
		}
	}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

// Register mounts the audit routes on the given admin group.
func (h *Handler) Register(admin *gin.RouterGroup) {
	admin.GET("/audit-logs", h.List)
}
