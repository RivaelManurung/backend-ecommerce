// Package reports aggregates orders, customers and products into the super-admin
// analytics overview. Aggregation runs in-memory over the stored records, which
// is appropriate for a single-store catalog's volume.
package reports

import (
	"context"
	"sort"
	"strconv"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type DayPoint struct {
	Date   string `json:"date"`
	Amount int    `json:"amount"`
	Orders int    `json:"orders"`
}

type TopProduct struct {
	ProductID string `json:"productId"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	Revenue   int    `json:"revenue"`
}

type Overview struct {
	RangeDays       int            `json:"rangeDays"`
	TotalRevenue    int            `json:"totalRevenue"`
	OrderCount      int            `json:"orderCount"`
	PaidOrderCount  int            `json:"paidOrderCount"`
	AvgOrderValue   int            `json:"avgOrderValue"`
	NewCustomers    int            `json:"newCustomers"`
	Revenue         []DayPoint     `json:"revenue"`
	StatusBreakdown map[string]int `json:"statusBreakdown"`
	TopProducts     []TopProduct   `json:"topProducts"`
}

type Service struct {
	store domain.Store
}

func NewService(store domain.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Overview(ctx context.Context, days int) (*Overview, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	now := time.Now().UTC()
	cutoff := now.AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)

	orders, _, err := s.store.Orders().List(ctx, domain.OrderFilter{Limit: 5000})
	if err != nil {
		return nil, apperror.Internal("Failed to load orders")
	}

	ov := &Overview{RangeDays: days, StatusBreakdown: map[string]int{}}
	byDay := map[string]*DayPoint{}
	for d := 0; d < days; d++ {
		key := cutoff.AddDate(0, 0, d).Format("2006-01-02")
		byDay[key] = &DayPoint{Date: key}
	}
	topByProduct := map[string]*TopProduct{}

	for i := range orders {
		o := &orders[i]
		if o.CreatedAt.Before(cutoff) {
			continue
		}
		ov.OrderCount++
		ov.StatusBreakdown[o.Status]++
		paid := o.Payment.Status == domain.PaymentPaid
		if paid {
			ov.PaidOrderCount++
			ov.TotalRevenue += o.Total
			if dp := byDay[o.CreatedAt.Format("2006-01-02")]; dp != nil {
				dp.Amount += o.Total
				dp.Orders++
			}
			for _, it := range o.Items {
				tp := topByProduct[it.ProductID]
				if tp == nil {
					tp = &TopProduct{ProductID: it.ProductID, Name: it.Name}
					topByProduct[it.ProductID] = tp
				}
				tp.Quantity += it.Quantity
				tp.Revenue += it.LineTotal
			}
		}
	}
	if ov.PaidOrderCount > 0 {
		ov.AvgOrderValue = ov.TotalRevenue / ov.PaidOrderCount
	}

	// Ordered revenue series.
	ov.Revenue = make([]DayPoint, 0, days)
	for d := 0; d < days; d++ {
		key := cutoff.AddDate(0, 0, d).Format("2006-01-02")
		ov.Revenue = append(ov.Revenue, *byDay[key])
	}

	// Top 5 products by revenue.
	tops := make([]TopProduct, 0, len(topByProduct))
	for _, tp := range topByProduct {
		tops = append(tops, *tp)
	}
	sort.SliceStable(tops, func(a, b int) bool { return tops[a].Revenue > tops[b].Revenue })
	if len(tops) > 5 {
		tops = tops[:5]
	}
	ov.TopProducts = tops

	// New customers in range.
	customers, _, err := s.store.Users().List(ctx, domain.UserListFilter{Role: domain.RoleCustomer, Limit: 5000})
	if err == nil {
		for i := range customers {
			if !customers[i].CreatedAt.Before(cutoff) {
				ov.NewCustomers++
			}
		}
	}
	return ov, nil
}

// --- Handler ---

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Overview(c *gin.Context) {
	days, _ := strconv.Atoi(c.Query("days"))
	ov, err := h.svc.Overview(c.Request.Context(), days)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, ov)
}

// Register mounts report routes on the admin group.
func (h *Handler) Register(admin *gin.RouterGroup) {
	admin.GET("/reports/overview", h.Overview)
}
