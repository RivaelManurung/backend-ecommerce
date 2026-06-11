// Package setting manages the singleton company profile document.
package setting

import (
	"context"
	"errors"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

type Request struct {
	CompanyName string         `json:"companyName" binding:"required,min=2,max=120"`
	Tagline     string         `json:"tagline" binding:"max=200"`
	Email       string         `json:"email" binding:"omitempty,email"`
	Phone       string         `json:"phone" binding:"max=40"`
	WhatsApp    string         `json:"whatsapp" binding:"max=40"`
	Address     string         `json:"address" binding:"max=400"`
	LogoURL     string         `json:"logoUrl" binding:"omitempty,url"`
	Socials     domain.Socials `json:"socials"`
}

type Service struct {
	repo  domain.SettingRepository
	audit *auditlog.Service
}

func NewService(repo domain.SettingRepository, audit *auditlog.Service) *Service {
	return &Service{repo: repo, audit: audit}
}

func (s *Service) Get(ctx context.Context) (*domain.Setting, error) {
	st, err := s.repo.Get(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return &domain.Setting{ID: id.New()}, nil // empty defaults
		}
		return nil, apperror.Internal("Failed to load settings")
	}
	return st, nil
}

func (s *Service) Update(ctx context.Context, actor domain.Actor, req Request) (*domain.Setting, error) {
	existing, _ := s.Get(ctx)
	st := &domain.Setting{
		ID:          existing.ID,
		CompanyName: req.CompanyName,
		Tagline:     req.Tagline,
		Email:       req.Email,
		Phone:       req.Phone,
		WhatsApp:    req.WhatsApp,
		Address:     req.Address,
		LogoURL:     req.LogoURL,
		Socials:     req.Socials,
		UpdatedAt:   time.Now().UTC(),
	}
	if st.ID == "" {
		st.ID = id.New()
	}
	if err := s.repo.Upsert(ctx, st); err != nil {
		return nil, apperror.Internal("Failed to save settings")
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "setting", st.ID, "Updated company settings")
	return st, nil
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Get(c *gin.Context) {
	st, err := h.svc.Get(c.Request.Context())
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, st)
}

func (h *Handler) Update(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	st, err := h.svc.Update(c.Request.Context(), middleware.ActorFrom(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, st)
}
