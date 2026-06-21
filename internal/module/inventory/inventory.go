// Package inventory exposes a flattened, stock-centric view across every product
// variant for the super-admin inventory screen, with low-stock filtering.
package inventory

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// DefaultLowStockThreshold flags variants at or below this quantity.
const DefaultLowStockThreshold = 5

// Row is one variant's stock position.
type Row struct {
	ProductID     string `json:"productId"`
	ProductName   string `json:"productName"`
	Slug          string `json:"slug"`
	ProductStatus string `json:"productStatus"`
	VariantID     string `json:"variantId"`
	VariantName   string `json:"variantName"`
	SKU           string `json:"sku"`
	Price         int    `json:"price"`
	Stock         int    `json:"stock"`
	Level         string `json:"level"` // out | low | ok
}

type Service struct {
	products domain.ProductRepository
}

func NewService(products domain.ProductRepository) *Service {
	return &Service{products: products}
}

// List returns variant stock rows, optionally limited to low/out-of-stock.
func (s *Service) List(ctx context.Context, search string, lowOnly bool, threshold int) ([]Row, error) {
	if threshold <= 0 {
		threshold = DefaultLowStockThreshold
	}
	products, _, err := s.products.List(ctx, domain.ProductFilter{Limit: 1000})
	if err != nil {
		return nil, apperror.Internal("Failed to load inventory")
	}
	rows := make([]Row, 0)
	for i := range products {
		p := &products[i]
		if search != "" && !strings.Contains(strings.ToLower(p.Name), strings.ToLower(search)) {
			continue
		}
		for _, v := range p.Variants {
			level := "ok"
			if v.Stock <= 0 {
				level = "out"
			} else if v.Stock <= threshold {
				level = "low"
			}
			if lowOnly && level == "ok" {
				continue
			}
			rows = append(rows, Row{
				ProductID: p.ID, ProductName: p.Name, Slug: p.Slug, ProductStatus: p.Status,
				VariantID: v.ID, VariantName: v.Name, SKU: v.SKU, Price: v.Price, Stock: v.Stock, Level: level,
			})
		}
	}
	// Lowest stock first so problems surface at the top.
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].Stock < rows[b].Stock })
	return rows, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	lowOnly := c.Query("low") == "true"
	threshold, _ := strconv.Atoi(c.Query("threshold"))
	rows, err := h.svc.List(c.Request.Context(), c.Query("search"), lowOnly, threshold)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"rows": rows, "threshold": orDefault(threshold)})
}

func orDefault(t int) int {
	if t <= 0 {
		return DefaultLowStockThreshold
	}
	return t
}

// Register mounts the inventory route on the admin group.
func (h *Handler) Register(admin *gin.RouterGroup) {
	admin.GET("/inventory", h.List)
}
