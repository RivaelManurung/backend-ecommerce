// Package auth handles login, logout and the current-user endpoint.
package auth

import (
	"context"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/security"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// --- DTOs ---

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
}

type LoginResponse struct {
	Token string       `json:"token"`
	User  *domain.User `json:"user"`
}

// --- Service ---

type Service struct {
	users  domain.UserRepository
	audit  *auditlog.Service
	secret string
	ttl    time.Duration
}

func NewService(users domain.UserRepository, audit *auditlog.Service, secret string, ttl time.Duration) *Service {
	return &Service{users: users, audit: audit, secret: secret, ttl: ttl}
}

func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	user, err := s.users.GetByEmail(ctx, req.Email)
	if err != nil || !user.Active || !security.CheckPassword(user.PasswordHash, req.Password) {
		// Uniform message to avoid leaking which accounts exist.
		return nil, apperror.Unauthorized("Invalid email or password")
	}
	token, err := security.SignToken(s.secret, security.Claims{
		Sub: user.ID, Email: user.Email, Role: user.Role,
	}, s.ttl, time.Now())
	if err != nil {
		return nil, apperror.Internal("Failed to issue token")
	}
	s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionLogin, "auth", user.ID, "Signed in")
	return &LoginResponse{Token: token, User: user}, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	res, err := h.svc.Login(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, res)
}

func (h *Handler) Logout(c *gin.Context) {
	actor := middleware.ActorFrom(c)
	h.svc.audit.Record(c.Request.Context(), actor, domain.ActionLogout, "auth", actor.ID, "Signed out")
	response.OK(c, gin.H{"message": "Signed out. Discard the token on the client."})
}

func (h *Handler) Me(c *gin.Context) {
	response.OK(c, gin.H{"user": middleware.CurrentUser(c)})
}
