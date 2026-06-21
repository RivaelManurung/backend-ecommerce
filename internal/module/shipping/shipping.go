// Package shipping computes Indonesian ongkir (shipping cost). It ships a
// zone-based offline calculator so checkout works without any courier API key;
// the Option/Rate surface is shaped so a real Biteship/RajaOngkir provider can
// replace the calculator later without touching callers.
package shipping

import (
	"context"
	"math"
	"strings"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/validate"

	"github.com/gin-gonic/gin"
)

// defaultItemWeight is used when a variant has no weight recorded, so ongkir is
// never zero for a real product.
const defaultItemWeight = 500 // grams

// Option is a quotable courier service.
type Option struct {
	Courier string `json:"courier"`
	Service string `json:"service"`
	ETA     string `json:"eta"`
	Cost    int    `json:"cost"`
}

// courierRate defines per-zone pricing for one courier service.
type courierRate struct {
	courier string
	service string
	// perKg[zone] = price per kilogram (zones 1..3).
	perKg map[int]int
	eta   map[int]string
}

var rates = []courierRate{
	{"JNE", "REG", map[int]int{1: 10000, 2: 20000, 3: 33000}, map[int]string{1: "1-2 hari", 2: "3-5 hari", 3: "5-9 hari"}},
	{"J&T", "EZ", map[int]int{1: 9000, 2: 19000, 3: 32000}, map[int]string{1: "2-3 hari", 2: "3-6 hari", 3: "6-10 hari"}},
	{"SiCepat", "REG", map[int]int{1: 9500, 2: 18500, 3: 31000}, map[int]string{1: "1-3 hari", 2: "3-5 hari", 3: "5-8 hari"}},
}

// Service is the zone-based calculator. originProvince fixes the dispatch zone.
type Service struct {
	originProvince string
}

func NewService(originProvince string) *Service {
	return &Service{originProvince: originProvince}
}

// Quote returns every courier option for a destination + total weight.
func (s *Service) Quote(destProvince string, weightGrams int) []Option {
	zone := zoneFor(destProvince)
	kg := billableKg(weightGrams)
	out := make([]Option, 0, len(rates))
	for _, r := range rates {
		out = append(out, Option{
			Courier: r.courier, Service: r.service, ETA: r.eta[zone], Cost: r.perKg[zone] * kg,
		})
	}
	return out
}

// Rate resolves a single courier+service to its priced option, re-computing the
// cost server-side so a tampered client cost can never be trusted at checkout.
func (s *Service) Rate(courier, service, destProvince string, weightGrams int) (Option, bool) {
	zone := zoneFor(destProvince)
	kg := billableKg(weightGrams)
	for _, r := range rates {
		if strings.EqualFold(r.courier, courier) && strings.EqualFold(r.service, service) {
			return Option{Courier: r.courier, Service: r.service, ETA: r.eta[zone], Cost: r.perKg[zone] * kg}, true
		}
	}
	return Option{}, false
}

// CartWeight sums the total weight (grams) of a user's cart, resolving each
// variant's recorded weight (falling back to a default per unit). Returns 0 when
// the cart is empty or missing. Shared by the quote endpoint and checkout.
func CartWeight(ctx context.Context, carts domain.CartRepository, products domain.ProductRepository, userID string) int {
	cart, err := carts.Get(ctx, userID)
	if err != nil || cart == nil {
		return 0
	}
	total := 0
	for _, ci := range cart.Items {
		unit := defaultItemWeight
		if prod, perr := products.GetByID(ctx, ci.ProductID); perr == nil {
			for i := range prod.Variants {
				if prod.Variants[i].ID == ci.VariantID {
					if prod.Variants[i].Weight > 0 {
						unit = prod.Variants[i].Weight
					}
					break
				}
			}
		}
		total += unit * ci.Quantity
	}
	return total
}

// billableKg rounds grams up to whole kilograms, minimum 1kg.
func billableKg(grams int) int {
	if grams <= 0 {
		grams = defaultItemWeight
	}
	kg := int(math.Ceil(float64(grams) / 1000))
	if kg < 1 {
		kg = 1
	}
	return kg
}

// zoneFor maps a destination province to a pricing zone (1 Jawa, 2 Sumatra/
// Bali/Kalimantan, 3 eastern Indonesia). Unknown provinces default to zone 2.
func zoneFor(province string) int {
	p := strings.ToLower(strings.TrimSpace(province))
	for _, z1 := range []string{"jakarta", "jawa", "yogyakarta", "banten", "diy"} {
		if strings.Contains(p, z1) {
			return 1
		}
	}
	for _, z3 := range []string{"sulawesi", "papua", "maluku", "nusa tenggara", "ntt", "gorontalo"} {
		if strings.Contains(p, z3) {
			return 3
		}
	}
	return 2
}

// --- Handler ---

type QuoteRequest struct {
	Province string `json:"province" binding:"required"`
	City     string `json:"city" binding:"omitempty"`
}

type Handler struct {
	svc      *Service
	carts    domain.CartRepository
	products domain.ProductRepository
}

func NewHandler(svc *Service, carts domain.CartRepository, products domain.ProductRepository) *Handler {
	return &Handler{svc: svc, carts: carts, products: products}
}

// Quote returns ongkir options for the signed-in user's current cart weight.
func (h *Handler) Quote(c *gin.Context) {
	var req QuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, validate.FromBindingError(err))
		return
	}
	uid := ""
	if u := middleware.CurrentUser(c); u != nil {
		uid = u.ID
	}
	weight := CartWeight(c.Request.Context(), h.carts, h.products, uid)
	if weight == 0 {
		response.Fail(c, apperror.Conflict("Your cart is empty"))
		return
	}
	response.OK(c, gin.H{"options": h.svc.Quote(req.Province, weight), "weight": weight})
}

// Register mounts shipping routes on an authenticated group.
func (h *Handler) Register(authed *gin.RouterGroup) {
	authed.POST("/shipping/quote", h.Quote)
}
