// Package auth handles login, logout and the current-user endpoint.
package auth

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/googleauth"
	"e-katalog/backend/internal/pkg/id"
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

// RegisterRequest is the public storefront sign-up payload. It can only ever
// create a customer account; admin accounts are provisioned via seeding.
type RegisterRequest struct {
	Name     string `json:"name" binding:"required,min=2,max=80"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6,max=72"`
}

// GoogleLoginRequest carries the ID token issued by Google Identity Services.
type GoogleLoginRequest struct {
	IDToken string `json:"idToken" binding:"required"`
}

type ForgotPasswordRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type ResetPasswordRequest struct {
	Token    string `json:"token" binding:"required"`
	Password string `json:"password" binding:"required,min=6,max=72"`
}

// resetTokenTTL is how long a password-reset link stays valid.
const resetTokenTTL = time.Hour

// Mailer delivers transactional emails. The default logs the link; swap in an
// SMTP/Resend implementation in production.
type Mailer interface {
	SendPasswordReset(ctx context.Context, to, resetURL string) error
}

// LogMailer writes the reset link to the server log (development fallback).
type LogMailer struct{}

func (LogMailer) SendPasswordReset(_ context.Context, to, resetURL string) error {
	log.Printf("[mail] password reset for %s: %s", to, resetURL)
	return nil
}

type LoginResponse struct {
	Token string       `json:"token"`
	User  *domain.User `json:"user"`
}

// --- Service ---

type Service struct {
	users      domain.UserRepository
	audit      *auditlog.Service
	secret     string
	ttl        time.Duration
	google     *googleauth.Verifier // nil when Google sign-in is not configured
	mailer     Mailer
	appBaseURL string
}

func NewService(users domain.UserRepository, audit *auditlog.Service, secret string, ttl time.Duration, google *googleauth.Verifier, mailer Mailer, appBaseURL string) *Service {
	return &Service{users: users, audit: audit, secret: secret, ttl: ttl, google: google, mailer: mailer, appBaseURL: appBaseURL}
}

func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	user, err := s.users.GetByEmail(ctx, email)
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

// Register creates a new customer account and returns a session token. Email is
// normalised to lower-case; a duplicate email yields a 409 Conflict.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (*LoginResponse, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))

	existing, err := s.users.GetByEmail(ctx, email)
	if err == nil && existing != nil {
		return nil, apperror.Conflict("An account with this email already exists")
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, apperror.Internal("Failed to check email availability")
	}

	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return nil, apperror.Internal("Failed to secure password")
	}

	now := time.Now().UTC()
	user := &domain.User{
		ID:           id.New(),
		Name:         strings.TrimSpace(req.Name),
		Email:        email,
		PasswordHash: hash,
		Role:         domain.RoleCustomer,
		Active:       true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.users.Create(ctx, user); err != nil {
		return nil, apperror.Internal("Failed to create account")
	}

	token, err := security.SignToken(s.secret, security.Claims{
		Sub: user.ID, Email: user.Email, Role: user.Role,
	}, s.ttl, now)
	if err != nil {
		return nil, apperror.Internal("Failed to issue token")
	}

	s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionCreate, "user", user.ID, "Customer registered")
	return &LoginResponse{Token: token, User: user}, nil
}

// GoogleLogin verifies a Google ID token and signs the user in, creating a
// customer account on first use. Existing accounts (any role) keep their role.
func (s *Service) GoogleLogin(ctx context.Context, idToken string) (*LoginResponse, error) {
	if s.google == nil {
		return nil, apperror.BadRequest("Google sign-in is not configured")
	}
	claims, err := s.google.Verify(ctx, idToken)
	if err != nil {
		return nil, apperror.Unauthorized("Could not verify Google sign-in")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))

	user, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		now := time.Now().UTC()
		user = &domain.User{
			ID: id.New(), Name: strings.TrimSpace(claims.Name), Email: email,
			PasswordHash: "", Role: domain.RoleCustomer, Active: true,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := s.users.Create(ctx, user); err != nil {
			return nil, apperror.Internal("Failed to create account")
		}
		s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionCreate, "user", user.ID, "Customer registered via Google")
	} else if err != nil {
		return nil, apperror.Internal("Failed to look up account")
	} else if !user.Active {
		return nil, apperror.Unauthorized("This account is disabled")
	}

	token, err := security.SignToken(s.secret, security.Claims{
		Sub: user.ID, Email: user.Email, Role: user.Role,
	}, s.ttl, time.Now())
	if err != nil {
		return nil, apperror.Internal("Failed to issue token")
	}
	s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionLogin, "auth", user.ID, "Signed in with Google")
	return &LoginResponse{Token: token, User: user}, nil
}

// ForgotPassword issues a reset token and emails the link. It always reports
// success (the caller returns a generic message) so attackers can't probe which
// emails have accounts.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil || !user.Active {
		return nil // no enumeration
	}
	secret, err := security.GenerateToken()
	if err != nil {
		return apperror.Internal("Failed to start password reset")
	}
	expiry := time.Now().Add(resetTokenTTL).UTC()
	user.ResetHash = security.HashToken(secret)
	user.ResetExpiry = &expiry
	user.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, user); err != nil {
		return apperror.Internal("Failed to start password reset")
	}
	// The link carries the user id + secret so reset needs no token lookup.
	token := user.ID + "." + secret
	resetURL := strings.TrimRight(s.appBaseURL, "/") + "/reset-password?token=" + token
	if s.mailer != nil {
		_ = s.mailer.SendPasswordReset(ctx, email, resetURL)
	}
	s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionUpdate, "auth", user.ID, "Requested password reset")
	return nil
}

// ResetPassword validates a reset token and sets a new password, then clears the
// token so it can't be reused.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	userID, secret, ok := strings.Cut(token, ".")
	if !ok || userID == "" || secret == "" {
		return apperror.BadRequest("Invalid or expired reset link")
	}
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return apperror.BadRequest("Invalid or expired reset link")
	}
	if user.ResetExpiry == nil || time.Now().After(*user.ResetExpiry) || !security.TokenMatches(secret, user.ResetHash) {
		return apperror.BadRequest("Invalid or expired reset link")
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return apperror.Internal("Failed to update password")
	}
	user.PasswordHash = hash
	user.ResetHash = ""
	user.ResetExpiry = nil
	user.UpdatedAt = time.Now().UTC()
	if err := s.users.Update(ctx, user); err != nil {
		return apperror.Internal("Failed to update password")
	}
	s.audit.Record(ctx, domain.Actor{ID: user.ID, Email: user.Email}, domain.ActionUpdate, "auth", user.ID, "Password reset completed")
	return nil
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

func (h *Handler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	res, err := h.svc.Register(c.Request.Context(), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, res)
}

func (h *Handler) Google(c *gin.Context) {
	var req GoogleLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	res, err := h.svc.GoogleLogin(c.Request.Context(), req.IDToken)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, res)
}

func (h *Handler) ForgotPassword(c *gin.Context) {
	var req ForgotPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	if err := h.svc.ForgotPassword(c.Request.Context(), req.Email); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "If that email has an account, a reset link has been sent."})
}

func (h *Handler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	if err := h.svc.ResetPassword(c.Request.Context(), req.Token, req.Password); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "Your password has been updated. You can now sign in."})
}

func (h *Handler) Logout(c *gin.Context) {
	actor := middleware.ActorFrom(c)
	h.svc.audit.Record(c.Request.Context(), actor, domain.ActionLogout, "auth", actor.ID, "Signed out")
	response.OK(c, gin.H{"message": "Signed out. Discard the token on the client."})
}

func (h *Handler) Me(c *gin.Context) {
	response.OK(c, gin.H{"user": middleware.CurrentUser(c)})
}
