// Package cart implements the authenticated shopping cart: add/update/remove
// lines, clear, and merge a guest cart into the user's cart on sign-in. The
// cart stores only {productId, variantId, quantity}; prices, names, images and
// stock are resolved live from products on every read so totals never go stale.
package cart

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

type AddItemRequest struct {
	ProductID string `json:"productId" binding:"required"`
	VariantID string `json:"variantId" binding:"required"`
	Quantity  int    `json:"quantity" binding:"required,gte=1,lte=99"`
}

type UpdateItemRequest struct {
	// No `required`: gin treats 0 as the zero value and would reject it, but a
	// quantity of 0 is the explicit "remove this line" signal.
	Quantity int `json:"quantity" binding:"gte=0,lte=99"`
}

type MergeRequest struct {
	Items []AddItemRequest `json:"items" binding:"dive"`
}

// --- Resolved view returned to clients ---

type CartLine struct {
	ProductID   string `json:"productId"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	VariantID   string `json:"variantId"`
	VariantName string `json:"variantName"`
	Price       int    `json:"price"`
	Quantity    int    `json:"quantity"`
	Stock       int    `json:"stock"`
	LineTotal   int    `json:"lineTotal"`
	Available   bool   `json:"available"`
}

type CartView struct {
	Items    []CartLine `json:"items"`
	Subtotal int        `json:"subtotal"`
	Count    int        `json:"count"`
	Currency string     `json:"currency"`
}

// --- Service ---

const maxQtyPerLine = 99

type Service struct {
	carts    domain.CartRepository
	products domain.ProductRepository
}

func NewService(carts domain.CartRepository, products domain.ProductRepository) *Service {
	return &Service{carts: carts, products: products}
}

// load returns the user's stored cart, or an empty one when none exists.
func (s *Service) load(ctx context.Context, userID string) (*domain.Cart, error) {
	c, err := s.carts.Get(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return &domain.Cart{UserID: userID, Items: []domain.CartItem{}}, nil
		}
		return nil, apperror.Internal("Failed to load cart")
	}
	if c.Items == nil {
		c.Items = []domain.CartItem{}
	}
	return c, nil
}

func (s *Service) Get(ctx context.Context, userID string) (*CartView, error) {
	c, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.resolve(ctx, c), nil
}

// AddItem adds (or increments) a line. Quantity is capped at available stock.
func (s *Service) AddItem(ctx context.Context, userID string, req AddItemRequest) (*CartView, error) {
	prod, variant, err := s.lookup(ctx, req.ProductID, req.VariantID)
	if err != nil {
		return nil, err
	}
	if variant.Stock <= 0 {
		return nil, apperror.Conflict("This item is out of stock")
	}

	c, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	s.upsertLine(c, prod.ID, variant.ID, req.Quantity, variant.Stock)
	if err := s.persist(ctx, c); err != nil {
		return nil, err
	}
	return s.resolve(ctx, c), nil
}

// UpdateItem sets the absolute quantity for a line; 0 removes it.
func (s *Service) UpdateItem(ctx context.Context, userID, variantID string, qty int) (*CartView, error) {
	c, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	idx := indexOf(c.Items, variantID)
	if idx < 0 {
		return nil, apperror.NotFound("Item not found in cart")
	}
	if qty <= 0 {
		c.Items = append(c.Items[:idx], c.Items[idx+1:]...)
	} else {
		// Re-check live stock so a quantity bump can't exceed availability.
		_, variant, err := s.lookup(ctx, c.Items[idx].ProductID, variantID)
		if err != nil {
			return nil, err
		}
		if qty > variant.Stock {
			qty = variant.Stock
		}
		c.Items[idx].Quantity = qty
	}
	if err := s.persist(ctx, c); err != nil {
		return nil, err
	}
	return s.resolve(ctx, c), nil
}

func (s *Service) RemoveItem(ctx context.Context, userID, variantID string) (*CartView, error) {
	c, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	if idx := indexOf(c.Items, variantID); idx >= 0 {
		c.Items = append(c.Items[:idx], c.Items[idx+1:]...)
	}
	if err := s.persist(ctx, c); err != nil {
		return nil, err
	}
	return s.resolve(ctx, c), nil
}

func (s *Service) Clear(ctx context.Context, userID string) (*CartView, error) {
	if err := s.carts.Delete(ctx, userID); err != nil {
		return nil, apperror.Internal("Failed to clear cart")
	}
	return &CartView{Items: []CartLine{}, Currency: "IDR"}, nil
}

// Merge folds guest-cart items into the user's cart. Unknown/unavailable items
// are skipped silently so a sign-in never fails because of a stale local cart.
func (s *Service) Merge(ctx context.Context, userID string, items []AddItemRequest) (*CartView, error) {
	c, err := s.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Quantity <= 0 {
			continue
		}
		_, variant, lookErr := s.lookup(ctx, it.ProductID, it.VariantID)
		if lookErr != nil || variant.Stock <= 0 {
			continue
		}
		s.upsertLine(c, it.ProductID, variant.ID, it.Quantity, variant.Stock)
	}
	if err := s.persist(ctx, c); err != nil {
		return nil, err
	}
	return s.resolve(ctx, c), nil
}

// --- internals ---

// lookup validates that the product is published and the variant exists.
func (s *Service) lookup(ctx context.Context, productID, variantID string) (*domain.Product, *domain.ProductVariant, error) {
	prod, err := s.products.GetByID(ctx, productID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, apperror.NotFound("Product not found")
		}
		return nil, nil, apperror.Internal("Failed to load product")
	}
	if prod.Status != domain.ProductPublished {
		return nil, nil, apperror.Conflict("This product is not available")
	}
	for i := range prod.Variants {
		if prod.Variants[i].ID == variantID {
			return prod, &prod.Variants[i], nil
		}
	}
	return nil, nil, apperror.NotFound("Product option not found")
}

// upsertLine adds qty to an existing line (capped at stock) or appends a new one.
func (s *Service) upsertLine(c *domain.Cart, productID, variantID string, qty, stock int) {
	if idx := indexOf(c.Items, variantID); idx >= 0 {
		c.Items[idx].Quantity = clamp(c.Items[idx].Quantity+qty, 1, min(stock, maxQtyPerLine))
		return
	}
	c.Items = append(c.Items, domain.CartItem{
		ProductID: productID, VariantID: variantID,
		Quantity: clamp(qty, 1, min(stock, maxQtyPerLine)),
	})
}

func (s *Service) persist(ctx context.Context, c *domain.Cart) error {
	c.UpdatedAt = time.Now().UTC()
	if err := s.carts.Save(ctx, c); err != nil {
		return apperror.Internal("Failed to save cart")
	}
	return nil
}

// resolve turns stored items into a priced, stock-checked view. Lines whose
// product/variant no longer resolves are marked unavailable and excluded from
// the subtotal, but kept so the UI can prompt the shopper to remove them.
func (s *Service) resolve(ctx context.Context, c *domain.Cart) *CartView {
	view := &CartView{Items: make([]CartLine, 0, len(c.Items)), Currency: "IDR"}
	for _, it := range c.Items {
		line := CartLine{
			ProductID: it.ProductID, VariantID: it.VariantID, Quantity: it.Quantity,
		}
		prod, err := s.products.GetByID(ctx, it.ProductID)
		if err == nil && prod.Status == domain.ProductPublished {
			line.Slug = prod.Slug
			line.Name = prod.Name
			line.Image = primaryImage(prod)
			if v := findVariant(prod, it.VariantID); v != nil {
				line.VariantName = v.Name
				line.Price = v.Price
				if line.Price == 0 {
					line.Price = prod.BasePrice
				}
				line.Stock = v.Stock
				line.Available = v.Stock > 0
			}
		}
		if line.Available {
			line.LineTotal = line.Price * line.Quantity
			view.Subtotal += line.LineTotal
		}
		view.Count += line.Quantity
		view.Items = append(view.Items, line)
	}
	return view
}

// Currency is a no-op placeholder kept off CartLine; currency lives on CartView.
func (l *CartLine) Currency() {}

func findVariant(p *domain.Product, variantID string) *domain.ProductVariant {
	for i := range p.Variants {
		if p.Variants[i].ID == variantID {
			return &p.Variants[i]
		}
	}
	return nil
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

func indexOf(items []domain.CartItem, variantID string) int {
	for i := range items {
		if items[i].VariantID == variantID {
			return i
		}
	}
	return -1
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Get(c *gin.Context) {
	view, err := h.svc.Get(c.Request.Context(), userID(c))
	respond(c, view, err)
}

func (h *Handler) Add(c *gin.Context) {
	var req AddItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	view, err := h.svc.AddItem(c.Request.Context(), userID(c), req)
	respond(c, view, err)
}

func (h *Handler) Update(c *gin.Context) {
	var req UpdateItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	view, err := h.svc.UpdateItem(c.Request.Context(), userID(c), c.Param("variantId"), req.Quantity)
	respond(c, view, err)
}

func (h *Handler) Remove(c *gin.Context) {
	view, err := h.svc.RemoveItem(c.Request.Context(), userID(c), c.Param("variantId"))
	respond(c, view, err)
}

func (h *Handler) Clear(c *gin.Context) {
	view, err := h.svc.Clear(c.Request.Context(), userID(c))
	respond(c, view, err)
}

func (h *Handler) Merge(c *gin.Context) {
	var req MergeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	view, err := h.svc.Merge(c.Request.Context(), userID(c), req.Items)
	respond(c, view, err)
}

func respond(c *gin.Context, view *CartView, err error) {
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, view)
}

func userID(c *gin.Context) string {
	if u := middleware.CurrentUser(c); u != nil {
		return u.ID
	}
	return ""
}

// Register mounts cart routes on an already-authenticated group.
func (h *Handler) Register(authed *gin.RouterGroup) {
	g := authed.Group("/cart")
	g.GET("", h.Get)
	g.POST("/items", h.Add)
	g.PATCH("/items/:variantId", h.Update)
	g.DELETE("/items/:variantId", h.Remove)
	g.DELETE("", h.Clear)
	g.POST("/merge", h.Merge)
}
