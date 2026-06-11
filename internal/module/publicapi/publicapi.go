// Package publicapi exposes the unauthenticated storefront endpoints. It only
// ever returns active categories and published products.
package publicapi

import (
	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/module/inquiry"
	"e-katalog/backend/internal/module/product"
	"e-katalog/backend/internal/module/setting"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	store     domain.Store
	products  *product.Service
	inquiries *inquiry.Service
	settings  *setting.Service
}

func NewHandler(store domain.Store, products *product.Service, inquiries *inquiry.Service, settings *setting.Service) *Handler {
	return &Handler{store: store, products: products, inquiries: inquiries, settings: settings}
}

// Categories returns active categories ordered by sortOrder.
func (h *Handler) Categories(c *gin.Context) {
	items, _, err := h.store.Categories().List(c.Request.Context(), domain.CategoryFilter{
		Status: domain.CategoryActive, Sort: "sortOrder", Order: "asc", Limit: 100,
	})
	if err != nil {
		response.Fail(c, apperror.Internal("Failed to load categories"))
		return
	}
	response.OK(c, items)
}

// Products returns published products with optional category/search filters.
func (h *Handler) Products(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	categoryID := ""
	if slug := c.Query("category"); slug != "" {
		cat, err := h.store.Categories().GetBySlug(c.Request.Context(), slug)
		if err != nil {
			// Unknown category → empty result set, not an error.
			response.Paginated(c, []domain.Product{}, pagination.BuildMeta(q, 0))
			return
		}
		categoryID = cat.ID
	}
	items, total, err := h.products.List(c.Request.Context(), domain.ProductFilter{
		OnlyPublished: true, Search: q.Search, CategoryID: categoryID,
		Sort: q.Sort, Order: q.Order, Limit: q.Limit, Offset: q.Offset(),
	})
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

// ProductBySlug returns a single published product, 404 for anything else.
func (h *Handler) ProductBySlug(c *gin.Context) {
	p, err := h.products.GetBySlug(c.Request.Context(), c.Param("slug"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	if p.Status != domain.ProductPublished {
		response.Fail(c, apperror.NotFound("Product not found"))
		return
	}
	response.OK(c, p)
}

// Settings returns the public company profile (branding, contact, socials).
func (h *Handler) Settings(c *gin.Context) {
	st, err := h.settings.Get(c.Request.Context())
	if err != nil {
		response.Fail(c, apperror.Internal("Failed to load settings"))
		return
	}
	response.OK(c, st)
}

// CreateInquiry accepts a public inquiry submission.
func (h *Handler) CreateInquiry(c *gin.Context) {
	var req inquiry.SubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	if _, err := h.inquiries.Submit(c.Request.Context(), req); err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, gin.H{"message": "Thank you. Your inquiry has been received."})
}

// Register mounts the public routes.
func (h *Handler) Register(public *gin.RouterGroup) {
	public.GET("/categories", h.Categories)
	public.GET("/products", h.Products)
	public.GET("/products/:slug", h.ProductBySlug)
	public.GET("/settings", h.Settings)
	public.POST("/inquiries", h.CreateInquiry)
}
