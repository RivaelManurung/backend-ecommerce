package memory

import (
	"context"

	"e-katalog/backend/internal/domain"
)

// Each repo is a typed view over *Store so it can reuse the shared mutex/maps.
type (
	userRepo     Store
	categoryRepo Store
	productRepo  Store
	cartRepo     Store
	wishlistRepo Store
	orderRepo    Store
	couponRepo   Store
	reviewRepo   Store
	inquiryRepo  Store
	settingRepo  Store
	auditRepo    Store
)

// ---------- users ----------

func (r *userRepo) Create(_ context.Context, u *domain.User) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[u.ID] = *u
	return nil
}

func (r *userRepo) GetByID(_ context.Context, idv string) (*domain.User, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := u
	return &cp, nil
}

func (r *userRepo) GetByEmail(_ context.Context, email string) (*domain.User, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if u.Email == email {
			cp := u
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *userRepo) Update(_ context.Context, u *domain.User) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[u.ID]; !ok {
		return domain.ErrNotFound
	}
	s.users[u.ID] = *u
	return nil
}

func (r *userRepo) List(_ context.Context, f domain.UserListFilter) ([]domain.User, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.User
	for _, u := range s.users {
		if f.Role != "" && u.Role != f.Role {
			continue
		}
		if len(f.Roles) > 0 && !stringInSlice(u.Role, f.Roles) {
			continue
		}
		if f.Active != nil && u.Active != *f.Active {
			continue
		}
		if f.Search != "" && !contains(u.Name, f.Search) && !contains(u.Email, f.Search) {
			continue
		}
		out = append(out, u)
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt) // newest first
	}, f.Offset, f.Limit)
	return page, total, nil
}

// ---------- categories ----------

func (r *categoryRepo) Create(_ context.Context, c *domain.Category) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.categories[c.ID] = *c
	return nil
}

func (r *categoryRepo) Update(_ context.Context, c *domain.Category) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.categories[c.ID]; !ok {
		return domain.ErrNotFound
	}
	s.categories[c.ID] = *c
	return nil
}

func (r *categoryRepo) Delete(_ context.Context, idv string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.categories[idv]; !ok {
		return domain.ErrNotFound
	}
	delete(s.categories, idv)
	return nil
}

func (r *categoryRepo) GetByID(_ context.Context, idv string) (*domain.Category, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.categories[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := c
	return &cp, nil
}

func (r *categoryRepo) GetBySlug(_ context.Context, slug string) (*domain.Category, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.categories {
		if c.Slug == slug {
			cp := c
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *categoryRepo) SlugExists(_ context.Context, slug, excludeID string) (bool, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.categories {
		if c.Slug == slug && c.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *categoryRepo) List(_ context.Context, f domain.CategoryFilter) ([]domain.Category, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []domain.Category
	for _, c := range s.categories {
		if f.Status != "" && c.Status != f.Status {
			continue
		}
		if !contains(c.Name, f.Search) {
			continue
		}
		out = append(out, c)
	}
	desc := f.Order == "desc"
	page, total := sortAndPage(out, func(i, j int) bool {
		switch f.Sort {
		case "name":
			return sortStrings(out[i].Name, out[j].Name, desc)
		case "sortOrder":
			return applyOrder(desc, out[i].SortOrder < out[j].SortOrder)
		default:
			return applyOrder(desc, out[i].CreatedAt.Before(out[j].CreatedAt))
		}
	}, f.Offset, f.Limit)
	return page, total, nil
}

func (r *categoryRepo) Count(_ context.Context) (int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.categories), nil
}

// ---------- products ----------

func (r *productRepo) Create(_ context.Context, p *domain.Product) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.products[p.ID] = cloneProduct(*p)
	return nil
}

func (r *productRepo) Update(_ context.Context, p *domain.Product) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.products[p.ID]; !ok {
		return domain.ErrNotFound
	}
	s.products[p.ID] = cloneProduct(*p)
	return nil
}

func (r *productRepo) Delete(_ context.Context, idv string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.products[idv]; !ok {
		return domain.ErrNotFound
	}
	delete(s.products, idv)
	return nil
}

func (r *productRepo) GetByID(_ context.Context, idv string) (*domain.Product, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.products[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := cloneProduct(p)
	return &cp, nil
}

func (r *productRepo) GetBySlug(_ context.Context, slug string) (*domain.Product, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.products {
		if p.Slug == slug {
			cp := cloneProduct(p)
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *productRepo) SlugExists(_ context.Context, slug, excludeID string) (bool, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.products {
		if p.Slug == slug && p.ID != excludeID {
			return true, nil
		}
	}
	return false, nil
}

func (r *productRepo) List(_ context.Context, f domain.ProductFilter) ([]domain.Product, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Resolve category slug → id once for public filtering.
	categorySlugID := ""
	if f.CategorySlug != "" {
		for _, c := range s.categories {
			if c.Slug == f.CategorySlug {
				categorySlugID = c.ID
				break
			}
		}
		if categorySlugID == "" {
			return []domain.Product{}, 0, nil
		}
	}

	var out []domain.Product
	for _, p := range s.products {
		if f.OnlyPublished && p.Status != domain.ProductPublished {
			continue
		}
		if f.Status != "" && p.Status != f.Status {
			continue
		}
		if f.CategoryID != "" && p.CategoryID != f.CategoryID {
			continue
		}
		if categorySlugID != "" && p.CategoryID != categorySlugID {
			continue
		}
		if f.Search != "" && !contains(p.Name, f.Search) && !contains(p.Description, f.Search) {
			continue
		}
		out = append(out, cloneProduct(p))
	}

	desc := f.Order == "desc"
	page, total := sortAndPage(out, func(i, j int) bool {
		switch f.Sort {
		case "name":
			return sortStrings(out[i].Name, out[j].Name, desc)
		case "basePrice":
			return applyOrder(desc, out[i].BasePrice < out[j].BasePrice)
		case "updatedAt":
			return applyOrder(desc, out[i].UpdatedAt.Before(out[j].UpdatedAt))
		default:
			return applyOrder(desc, out[i].CreatedAt.Before(out[j].CreatedAt))
		}
	}, f.Offset, f.Limit)
	return page, total, nil
}

func (r *productRepo) CountByCategory(_ context.Context, categoryID string) (int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, p := range s.products {
		if p.CategoryID == categoryID {
			n++
		}
	}
	return n, nil
}

func (r *productRepo) StatusCounts(_ context.Context) (domain.StatusCounts, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var sc domain.StatusCounts
	for _, p := range s.products {
		sc.Total++
		switch p.Status {
		case domain.ProductDraft:
			sc.Draft++
		case domain.ProductPublished:
			sc.Published++
		case domain.ProductArchived:
			sc.Archived++
		}
	}
	return sc, nil
}

// ---------- carts ----------

func cloneCart(c domain.Cart) domain.Cart {
	cp := c
	cp.Items = append([]domain.CartItem(nil), c.Items...)
	return cp
}

func (r *cartRepo) Get(_ context.Context, userID string) (*domain.Cart, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.carts[userID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := cloneCart(c)
	return &cp, nil
}

func (r *cartRepo) Save(_ context.Context, c *domain.Cart) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.carts[c.UserID] = cloneCart(*c)
	return nil
}

func (r *cartRepo) Delete(_ context.Context, userID string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.carts, userID)
	return nil
}

// ---------- wishlists ----------

func cloneWishlist(w domain.Wishlist) domain.Wishlist {
	cp := w
	cp.ProductIDs = append([]string(nil), w.ProductIDs...)
	return cp
}

func (r *wishlistRepo) Get(_ context.Context, userID string) (*domain.Wishlist, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	w, ok := s.wishlists[userID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := cloneWishlist(w)
	return &cp, nil
}

func (r *wishlistRepo) Save(_ context.Context, w *domain.Wishlist) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wishlists[w.UserID] = cloneWishlist(*w)
	return nil
}

func (r *wishlistRepo) Delete(_ context.Context, userID string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.wishlists, userID)
	return nil
}

// ---------- orders ----------

func cloneOrder(o domain.Order) domain.Order {
	cp := o
	cp.Items = append([]domain.OrderItem(nil), o.Items...)
	return cp
}

func (r *orderRepo) Create(_ context.Context, o *domain.Order) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orders[o.ID] = cloneOrder(*o)
	return nil
}

func (r *orderRepo) GetByID(_ context.Context, idv string) (*domain.Order, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.orders[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := cloneOrder(o)
	return &cp, nil
}

func (r *orderRepo) Update(_ context.Context, o *domain.Order) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orders[o.ID]; !ok {
		return domain.ErrNotFound
	}
	s.orders[o.ID] = cloneOrder(*o)
	return nil
}

func (r *orderRepo) List(_ context.Context, f domain.OrderFilter) ([]domain.Order, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.Order
	for _, o := range s.orders {
		if f.UserID != "" && o.UserID != f.UserID {
			continue
		}
		if f.Status != "" && o.Status != f.Status {
			continue
		}
		out = append(out, cloneOrder(o))
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt) // newest first
	}, f.Offset, f.Limit)
	return page, total, nil
}

// ---------- coupons ----------

func (r *couponRepo) Create(_ context.Context, c *domain.Coupon) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.coupons[c.ID] = *c
	return nil
}

func (r *couponRepo) Update(_ context.Context, c *domain.Coupon) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.coupons[c.ID]; !ok {
		return domain.ErrNotFound
	}
	s.coupons[c.ID] = *c
	return nil
}

func (r *couponRepo) Delete(_ context.Context, idv string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.coupons[idv]; !ok {
		return domain.ErrNotFound
	}
	delete(s.coupons, idv)
	return nil
}

func (r *couponRepo) GetByID(_ context.Context, idv string) (*domain.Coupon, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.coupons[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := c
	return &cp, nil
}

func (r *couponRepo) GetByCode(_ context.Context, code string) (*domain.Coupon, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.coupons {
		if c.Code == code {
			cp := c
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *couponRepo) List(_ context.Context, f domain.CouponFilter) ([]domain.Coupon, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.Coupon
	for _, c := range s.coupons {
		if f.Active != nil && c.Active != *f.Active {
			continue
		}
		if !contains(c.Code, f.Search) {
			continue
		}
		out = append(out, c)
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt)
	}, f.Offset, f.Limit)
	return page, total, nil
}

// ---------- reviews ----------

func (r *reviewRepo) Create(_ context.Context, rv *domain.Review) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviews[rv.ID] = *rv
	return nil
}

func (r *reviewRepo) Update(_ context.Context, rv *domain.Review) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.reviews[rv.ID]; !ok {
		return domain.ErrNotFound
	}
	s.reviews[rv.ID] = *rv
	return nil
}

func (r *reviewRepo) Delete(_ context.Context, idv string) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.reviews[idv]; !ok {
		return domain.ErrNotFound
	}
	delete(s.reviews, idv)
	return nil
}

func (r *reviewRepo) GetByID(_ context.Context, idv string) (*domain.Review, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	rv, ok := s.reviews[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := rv
	return &cp, nil
}

func (r *reviewRepo) List(_ context.Context, f domain.ReviewFilter) ([]domain.Review, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.Review
	for _, rv := range s.reviews {
		if f.ProductID != "" && rv.ProductID != f.ProductID {
			continue
		}
		if f.Status != "" && rv.Status != f.Status {
			continue
		}
		out = append(out, rv)
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt)
	}, f.Offset, f.Limit)
	return page, total, nil
}

// ---------- inquiries ----------

func (r *inquiryRepo) Create(_ context.Context, i *domain.Inquiry) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inquiries[i.ID] = *i
	return nil
}

func (r *inquiryRepo) Update(_ context.Context, i *domain.Inquiry) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.inquiries[i.ID]; !ok {
		return domain.ErrNotFound
	}
	s.inquiries[i.ID] = *i
	return nil
}

func (r *inquiryRepo) GetByID(_ context.Context, idv string) (*domain.Inquiry, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	i, ok := s.inquiries[idv]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := i
	return &cp, nil
}

func (r *inquiryRepo) List(_ context.Context, f domain.InquiryFilter) ([]domain.Inquiry, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.Inquiry
	for _, i := range s.inquiries {
		if f.Status != "" && i.Status != f.Status {
			continue
		}
		out = append(out, i)
	}
	desc := f.Order != "asc"
	page, total := sortAndPage(out, func(a, b int) bool {
		return applyOrder(desc, out[a].CreatedAt.Before(out[b].CreatedAt))
	}, f.Offset, f.Limit)
	return page, total, nil
}

func (r *inquiryRepo) CountByStatus(_ context.Context, status string) (int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, i := range s.inquiries {
		if i.Status == status {
			n++
		}
	}
	return n, nil
}

// ---------- settings ----------

func (r *settingRepo) Get(_ context.Context) (*domain.Setting, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.setting == nil {
		return nil, domain.ErrNotFound
	}
	cp := *s.setting
	return &cp, nil
}

func (r *settingRepo) Upsert(_ context.Context, st *domain.Setting) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *st
	s.setting = &cp
	return nil
}

// ---------- audit logs ----------

func (r *auditRepo) Create(_ context.Context, l *domain.AuditLog) error {
	s := (*Store)(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditlogs[l.ID] = *l
	return nil
}

func (r *auditRepo) List(_ context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	s := (*Store)(r)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.AuditLog
	for _, l := range s.auditlogs {
		if f.Action != "" && l.Action != f.Action {
			continue
		}
		if f.Entity != "" && l.Entity != f.Entity {
			continue
		}
		if f.ActorID != "" && l.ActorID != f.ActorID {
			continue
		}
		if f.From != nil && l.CreatedAt.Before(*f.From) {
			continue
		}
		if f.To != nil && !l.CreatedAt.Before(*f.To) {
			continue
		}
		out = append(out, l)
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt) // newest first
	}, f.Offset, f.Limit)
	return page, total, nil
}
