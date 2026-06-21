package product

import (
	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/pkg/pagination"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	q := pagination.Parse(c, "createdAt")
	f := domain.ProductFilter{
		Search: q.Search, Status: c.Query("status"), CategoryID: c.Query("categoryId"),
		Sort: q.Sort, Order: q.Order, Limit: q.Limit, Offset: q.Offset(),
	}
	items, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Paginated(c, items, pagination.BuildMeta(q, total))
}

func (h *Handler) Get(c *gin.Context) {
	p, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}

func (h *Handler) Create(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.Create(c.Request.Context(), middleware.ActorFrom(c), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, p)
}

func (h *Handler) Update(c *gin.Context) {
	var req Request
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.Update(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), middleware.ActorFrom(c), c.Param("id")); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "Product deleted"})
}

func (h *Handler) AddImage(c *gin.Context) {
	var req ImageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.AddImage(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, p)
}

func (h *Handler) DeleteImage(c *gin.Context) {
	p, err := h.svc.DeleteImage(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), c.Param("imageId"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}

func (h *Handler) AddVariant(c *gin.Context) {
	var req VariantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.AddVariant(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Created(c, p)
}

func (h *Handler) UpdateVariant(c *gin.Context) {
	var req VariantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.UpdateVariant(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), c.Param("variantId"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}

func (h *Handler) DeleteVariant(c *gin.Context) {
	p, err := h.svc.DeleteVariant(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), c.Param("variantId"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}

// Register mounts product + image + variant routes on the admin group.
func (h *Handler) Register(admin *gin.RouterGroup) {
	g := admin.Group("/products")
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)

	g.POST("/:id/images", h.AddImage)
	g.DELETE("/:id/images/:imageId", h.DeleteImage)

	g.POST("/:id/variants", h.AddVariant)
	g.PUT("/:id/variants/:variantId", h.UpdateVariant)
	g.DELETE("/:id/variants/:variantId", h.DeleteVariant)
	g.PATCH("/:id/variants/:variantId/stock", h.AdjustStock)
}

func (h *Handler) AdjustStock(c *gin.Context) {
	var req AdjustStockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	p, err := h.svc.AdjustStock(c.Request.Context(), middleware.ActorFrom(c), c.Param("id"), c.Param("variantId"), req)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, p)
}
