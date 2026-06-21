// Package wishlist implements the authenticated saved-products list: add/remove
// a product, list resolved items, and merge a guest wishlist on sign-in. It
// stores only product IDs; product details are resolved live on read.
package wishlist

import (
	"context"
	"errors"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// --- DTOs ---

type AddRequest struct {
	ProductID string `json:"productId" binding:"required"`
}

type MergeRequest struct {
	ProductIDs []string `json:"productIds"`
}

// WishlistItem is the resolved shape returned to clients (mirrors the frontend
// snapshot: id, slug, name, image, price, category).
type WishlistItem struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Image     string `json:"image"`
	Price     int    `json:"price"`
	Category  string `json:"category"`
	Available bool   `json:"available"`
}

// --- Service ---

type Service struct {
	wishlists domain.WishlistRepository
	products  domain.ProductRepository
}

func NewService(wishlists domain.WishlistRepository, products domain.ProductRepository) *Service {
	return &Service{wishlists: wishlists, products: products}
}

func (s *Service) load(ctx context.Context, userID string) (*domain.Wishlist, error) {
	w, err := s.wishlists.Get(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return &domain.Wishlist{UserID: userID, ProductIDs: []string{}}, nil
		}
		return nil, apperror.Internal("Failed to load wishlist")
	}
	if w.ProductIDs == nil {
		w.ProductIDs = []string{}
	}
	return w, nil
}

func (s *Service) Get(ctx context.Context, userID string) ([]WishlistItem, error) {
	w, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.resolve(ctx, w.ProductIDs), nil
}

// Add saves a published product. Adding one already present is a no-op.
func (s *Service) Add(ctx context.Context, userID, productID string) ([]WishlistItem, error) {
	prod, err := s.products.GetByID(ctx, productID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, apperror.NotFound("Product not found")
		}
		return nil, apperror.Internal("Failed to load product")
	}
	if prod.Status != domain.ProductPublished {
		return nil, apperror.Conflict("This product is not available")
	}
	w, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !contains(w.ProductIDs, productID) {
		w.ProductIDs = append(w.ProductIDs, productID)
		if err := s.persist(ctx, w); err != nil {
			return nil, err
		}
	}
	return s.resolve(ctx, w.ProductIDs), nil
}

func (s *Service) Remove(ctx context.Context, userID, productID string) ([]WishlistItem, error) {
	w, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	w.ProductIDs = remove(w.ProductIDs, productID)
	if err := s.persist(ctx, w); err != nil {
		return nil, err
	}
	return s.resolve(ctx, w.ProductIDs), nil
}

// Merge folds guest product IDs in, skipping unknown/unpublished ones silently.
func (s *Service) Merge(ctx context.Context, userID string, ids []string) ([]WishlistItem, error) {
	w, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, pid := range ids {
		if contains(w.ProductIDs, pid) {
			continue
		}
		prod, lookErr := s.products.GetByID(ctx, pid)
		if lookErr != nil || prod.Status != domain.ProductPublished {
			continue
		}
		w.ProductIDs = append(w.ProductIDs, pid)
	}
	if err := s.persist(ctx, w); err != nil {
		return nil, err
	}
	return s.resolve(ctx, w.ProductIDs), nil
}

func (s *Service) persist(ctx context.Context, w *domain.Wishlist) error {
	w.UpdatedAt = time.Now().UTC()
	if err := s.wishlists.Save(ctx, w); err != nil {
		return apperror.Internal("Failed to save wishlist")
	}
	return nil
}

// resolve turns product IDs into display items, skipping products that no longer
// exist. Unpublished products are kept but flagged unavailable.
func (s *Service) resolve(ctx context.Context, ids []string) []WishlistItem {
	items := make([]WishlistItem, 0, len(ids))
	for _, pid := range ids {
		prod, err := s.products.GetByID(ctx, pid)
		if err != nil {
			continue
		}
		category := ""
		if prod.Category != nil {
			category = prod.Category.Name
		}
		items = append(items, WishlistItem{
			ID:        prod.ID,
			Slug:      prod.Slug,
			Name:      prod.Name,
			Image:     primaryImage(prod),
			Price:     prod.BasePrice,
			Category:  category,
			Available: prod.Status == domain.ProductPublished,
		})
	}
	return items
}

func primaryImage(p *domain.Product) string {
	for _, img := range p.Images {
		if img.IsPrimary {
			return img.URL
		}
	}
	if len(p.Images) > 0 {
		return p.Images[0].URL
	}
	return ""
}

func contains(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func remove(ids []string, id string) []string {
	out := ids[:0]
	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Get(c *gin.Context) {
	items, err := h.svc.Get(c.Request.Context(), userID(c))
	respond(c, items, err)
}

func (h *Handler) Add(c *gin.Context) {
	var req AddRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	items, err := h.svc.Add(c.Request.Context(), userID(c), req.ProductID)
	respond(c, items, err)
}

func (h *Handler) Remove(c *gin.Context) {
	items, err := h.svc.Remove(c.Request.Context(), userID(c), c.Param("productId"))
	respond(c, items, err)
}

func (h *Handler) Merge(c *gin.Context) {
	var req MergeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	items, err := h.svc.Merge(c.Request.Context(), userID(c), req.ProductIDs)
	respond(c, items, err)
}

func respond(c *gin.Context, items []WishlistItem, err error) {
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"items": items})
}

func userID(c *gin.Context) string {
	if u := middleware.CurrentUser(c); u != nil {
		return u.ID
	}
	return ""
}

// Register mounts wishlist routes on an already-authenticated group.
func (h *Handler) Register(authed *gin.RouterGroup) {
	g := authed.Group("/wishlist")
	g.GET("", h.Get)
	g.POST("/items", h.Add)
	g.DELETE("/items/:productId", h.Remove)
	g.POST("/merge", h.Merge)
}
