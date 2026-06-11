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
		out = append(out, l)
	}
	page, total := sortAndPage(out, func(a, b int) bool {
		return out[a].CreatedAt.After(out[b].CreatedAt) // newest first
	}, f.Offset, f.Limit)
	return page, total, nil
}
