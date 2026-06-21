// Package memory is an in-memory implementation of domain.Store. It is the
// default driver so the API runs and is testable without a mongod. It is
// concurrency-safe and seedable; data does not survive a restart.
package memory

import (
	"context"
	"sort"
	"strings"
	"sync"

	"e-katalog/backend/internal/domain"
)

// Store implements domain.Store with mutex-guarded maps.
type Store struct {
	mu         sync.RWMutex
	users      map[string]domain.User
	categories map[string]domain.Category
	products   map[string]domain.Product
	carts      map[string]domain.Cart
	wishlists  map[string]domain.Wishlist
	orders     map[string]domain.Order
	coupons    map[string]domain.Coupon
	reviews    map[string]domain.Review
	inquiries  map[string]domain.Inquiry
	auditlogs  map[string]domain.AuditLog
	setting    *domain.Setting
}

// New returns an empty in-memory store.
func New() *Store {
	return &Store{
		users:      make(map[string]domain.User),
		categories: make(map[string]domain.Category),
		products:   make(map[string]domain.Product),
		carts:      make(map[string]domain.Cart),
		wishlists:  make(map[string]domain.Wishlist),
		orders:     make(map[string]domain.Order),
		coupons:    make(map[string]domain.Coupon),
		reviews:    make(map[string]domain.Review),
		inquiries:  make(map[string]domain.Inquiry),
		auditlogs:  make(map[string]domain.AuditLog),
	}
}

func (s *Store) Users() domain.UserRepository          { return (*userRepo)(s) }
func (s *Store) Categories() domain.CategoryRepository { return (*categoryRepo)(s) }
func (s *Store) Products() domain.ProductRepository    { return (*productRepo)(s) }
func (s *Store) Carts() domain.CartRepository          { return (*cartRepo)(s) }
func (s *Store) Wishlists() domain.WishlistRepository  { return (*wishlistRepo)(s) }
func (s *Store) Orders() domain.OrderRepository        { return (*orderRepo)(s) }
func (s *Store) Coupons() domain.CouponRepository      { return (*couponRepo)(s) }
func (s *Store) Reviews() domain.ReviewRepository      { return (*reviewRepo)(s) }
func (s *Store) Inquiries() domain.InquiryRepository   { return (*inquiryRepo)(s) }
func (s *Store) Settings() domain.SettingRepository    { return (*settingRepo)(s) }
func (s *Store) AuditLogs() domain.AuditLogRepository  { return (*auditRepo)(s) }
func (s *Store) Close(_ context.Context) error         { return nil }

// --- helpers ---

func stringInSlice(v string, list []string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func contains(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func cloneProduct(p domain.Product) domain.Product {
	cp := p
	cp.Images = append([]domain.ProductImage(nil), p.Images...)
	cp.Variants = append([]domain.ProductVariant(nil), p.Variants...)
	cp.Category = nil
	return cp
}

// paginate slices a sorted list by offset/limit.
func paginate[T any](items []T, offset, limit int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if limit <= 0 || end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}

func applyOrder(desc bool, less bool) bool {
	if desc {
		return !less
	}
	return less
}

func sortStrings(a, b string, desc bool) bool {
	return applyOrder(desc, strings.ToLower(a) < strings.ToLower(b))
}

// stableSort sorts then applies pagination, returning the page and total.
func sortAndPage[T any](items []T, less func(i, j int) bool, offset, limit int) ([]T, int) {
	total := len(items)
	sort.SliceStable(items, less)
	return paginate(items, offset, limit), total
}
