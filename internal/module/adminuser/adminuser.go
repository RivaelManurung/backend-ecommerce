// Package adminuser implements super-admin management of back-office accounts:
// list/create/update admin and super_admin users and assign roles. Every route
// is restricted to super_admin. A super admin cannot lock themselves out by
// changing their own role or deactivating their own account.
package adminuser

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
	"e-katalog/backend/internal/pkg/security"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

var staffRoles = []string{domain.RoleAdmin, domain.RoleSuperAdmin}

// --- DTOs ---

type CreateRequest struct {
	Name     string `json:"name" binding:"required,min=2,max=80"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6,max=72"`
	Role     string `json:"role" binding:"required,oneof=admin super_admin"`
}

type UpdateRequest struct {
	Name   string `json:"name" binding:"required,min=2,max=80"`
	Role   string `json:"role" binding:"required,oneof=admin super_admin"`
	Active *bool  `json:"active"`
}

// --- Service ---

type Service struct {
	users domain.UserRepository
	audit *auditlog.Service
}

func NewService(users domain.UserRepository, audit *auditlog.Service) *Service {
	return &Service{users: users, audit: audit}
}

func (s *Service) List(ctx context.Context, f domain.UserListFilter) ([]domain.User, int, error) {
	f.Roles = staffRoles
	users, total, err := s.users.List(ctx, f)
	if err != nil {
		return nil, 0, apperror.Internal("Failed to load admins")
	}
	return users, total, nil
}

func (s *Service) Get(ctx context.Context, id string) (*domain.User, error) {
	u, err := s.users.GetByID(ctx, id)
	if err != nil || u.Role == domain.RoleCustomer {
		return nil, apperror.NotFound("Admin not found")
	}
	return u, nil
}

func (s *Service) Create(ctx context.Context, actor domain.Actor, req CreateRequest) (*domain.User, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if existing, err := s.users.GetByEmail(ctx, email); err == nil && existing != nil {
		return nil, apperror.Conflict("An account with this email already exists")
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, apperror.Internal("Failed to check email")
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return nil, apperror.Internal("Failed to secure password")
	}
	now := time.Now().UTC()
	u := &domain.User{
		ID: id.New(), Name: strings.TrimSpace(req.Name), Email: email, PasswordHash: hash,
		Role: req.Role, Active: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, apperror.Internal("Failed to create admin")
	}
	s.audit.Record(ctx, actor, domain.ActionCreate, "admin_user", u.ID, "Created "+u.Role+" "+u.Email)
	return u, nil
}

func (s *Service) Update(ctx context.Context, actor domain.Actor, id string, req UpdateRequest) (*domain.User, error) {
	u, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	// Guard against self-lockout.
	if u.ID == actor.ID {
		if req.Role != u.Role {
			return nil, apperror.BadRequest("You cannot change your own role")
		}
		if req.Active != nil && !*req.Active {
			return nil, apperror.BadRequest("You cannot deactivate your own account")
		}
	}
	u.Name = strings.TrimSpace(req.Name)
	u.Role = req.Role
	if req.Active != nil {
		u.Active = *req.Active
	}
	u.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, u); err != nil {
		return nil, apperror.Internal("Failed to update admin")
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "admin_user", u.ID, "Updated admin "+u.Email)
	return u, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	items, total, err := h.svc.List(c.Request.Context(), domain.UserListFilter{
		Search: q.Search, Limit: q.Limit, Offset: q.Offset(),
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Get(c *gin.Context) {
	u, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, u)
}

func (h *Handler) Create(c *gin.Context) {
	var req CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	u, err := h.svc.Create(c.Request.Context(), middleware.ActorFrom(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, u)
}

func (h *Handler) Update(c *gin.Context) {
	var req UpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	u, err := h.svc.Update(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, u)
}

// Register mounts admin-user routes; the whole group requires super_admin.
func (h *Handler) Register(admin *gin.RouterGroup) {
	g := admin.Group("/admin-users", middleware.RequireRole(domain.RoleSuperAdmin))
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PATCH("/:id", h.Update)
}
