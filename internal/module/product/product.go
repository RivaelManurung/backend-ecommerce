// Package product implements admin product CRUD, status-workflow enforcement,
// and embedded image/variant management. Public read access lives in publicapi.
package product

import (
	"context"
	"errors"
	"fmt"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/slugger"
)

// --- DTOs ---

type Request struct {
	Name        string `json:"name" binding:"required,min=2,max=140"`
	CategoryID  string `json:"categoryId" binding:"required"`
	Description string `json:"description" binding:"max=5000"`
	Status      string `json:"status" binding:"omitempty,oneof=draft published archived"`
	BasePrice   int    `json:"basePrice" binding:"gte=0"`
	Currency    string `json:"currency" binding:"omitempty,max=8"`
}

type ImageRequest struct {
	URL       string `json:"url" binding:"required,url"`
	Alt       string `json:"alt" binding:"max=140"`
	IsPrimary bool   `json:"isPrimary"`
	SortOrder int    `json:"sortOrder" binding:"gte=0"`
}

// AdjustStockRequest changes one variant's stock. Mode "set" stores an absolute
// value; "add" applies a signed delta (negative to remove). A reason is recorded
// in the audit trail.
type AdjustStockRequest struct {
	Mode     string `json:"mode" binding:"required,oneof=set add"`
	Quantity int    `json:"quantity"`
	Reason   string `json:"reason" binding:"max=200"`
}

type VariantRequest struct {
	Name   string `json:"name" binding:"required,max=140"`
	SKU    string `json:"sku" binding:"max=60"`
	Price  int    `json:"price" binding:"gte=0"`
	Stock  int    `json:"stock" binding:"gte=0"`
	Weight int    `json:"weight" binding:"gte=0,lte=100000"`
}

// allowedTransitions defines the product status workflow.
var allowedTransitions = map[string]map[string]bool{
	domain.ProductDraft:     {domain.ProductDraft: true, domain.ProductPublished: true},
	domain.ProductPublished: {domain.ProductPublished: true, domain.ProductArchived: true, domain.ProductDraft: true},
	domain.ProductArchived:  {domain.ProductArchived: true, domain.ProductPublished: true},
}

// --- Service ---

type Service struct {
	repo       domain.ProductRepository
	categories domain.CategoryRepository
	audit      *auditlog.Service
}

func NewService(repo domain.ProductRepository, categories domain.CategoryRepository, audit *auditlog.Service) *Service {
	return &Service{repo: repo, categories: categories, audit: audit}
}

func (s *Service) List(ctx context.Context, f domain.ProductFilter) ([]domain.Product, int, error) {
	items, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, 0, apperror.Internal("Failed to list products")
	}
	if err := s.ResolveCategories(ctx, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Service) Get(ctx context.Context, idv string) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return nil, notFound(err)
	}
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) GetBySlug(ctx context.Context, slug string) (*domain.Product, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, notFound(err)
	}
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) Create(ctx context.Context, actor domain.Actor, req Request) (*domain.Product, error) {
	if err := s.assertCategory(ctx, req.CategoryID); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	status := req.Status
	if status == "" {
		status = domain.ProductDraft
	}
	currency := req.Currency
	if currency == "" {
		currency = "IDR"
	}
	slug := slugger.Unique(req.Name, func(candidate string) bool {
		exists, _ := s.repo.SlugExists(ctx, candidate, "")
		return exists
	})
	p := &domain.Product{
		ID: id.New(), Name: req.Name, Slug: slug, CategoryID: req.CategoryID,
		Description: req.Description, Status: status, BasePrice: req.BasePrice,
		Currency: currency, Images: []domain.ProductImage{}, Variants: []domain.ProductVariant{},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, p); err != nil {
		return nil, apperror.Internal("Failed to create product")
	}
	s.audit.Record(ctx, actor, domain.ActionCreate, "product", p.ID, "Created product "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) Update(ctx context.Context, actor domain.Actor, idv string, req Request) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return nil, notFound(err)
	}
	if err := s.assertCategory(ctx, req.CategoryID); err != nil {
		return nil, err
	}
	newStatus := req.Status
	if newStatus == "" {
		newStatus = p.Status
	}
	if newStatus != p.Status {
		if allowed := allowedTransitions[p.Status]; !allowed[newStatus] {
			return nil, apperror.Validation("Invalid status transition", map[string]string{
				"status": "Cannot move a product from " + p.Status + " to " + newStatus,
			})
		}
	}
	if req.Name != p.Name {
		p.Slug = slugger.Unique(req.Name, func(candidate string) bool {
			exists, _ := s.repo.SlugExists(ctx, candidate, p.ID)
			return exists
		})
	}
	statusChanged := newStatus != p.Status
	p.Name = req.Name
	p.CategoryID = req.CategoryID
	p.Description = req.Description
	p.BasePrice = req.BasePrice
	if req.Currency != "" {
		p.Currency = req.Currency
	}
	p.Status = newStatus
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	action := domain.ActionUpdate
	summary := "Updated product " + p.Name
	if statusChanged {
		action = domain.ActionStatusChange
		summary = "Changed status of " + p.Name + " to " + p.Status
	}
	s.audit.Record(ctx, actor, action, "product", p.ID, summary)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) Delete(ctx context.Context, actor domain.Actor, idv string) error {
	p, err := s.repo.GetByID(ctx, idv)
	if err != nil {
		return notFound(err)
	}
	if err := s.repo.Delete(ctx, idv); err != nil {
		return notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionDelete, "product", idv, "Deleted product "+p.Name)
	return nil
}

// --- images ---

func (s *Service) AddImage(ctx context.Context, actor domain.Actor, productID string, req ImageRequest) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	img := domain.ProductImage{ID: id.New(), URL: req.URL, Alt: req.Alt, IsPrimary: req.IsPrimary, SortOrder: req.SortOrder}
	if img.IsPrimary {
		for i := range p.Images {
			p.Images[i].IsPrimary = false
		}
	}
	if len(p.Images) == 0 {
		img.IsPrimary = true // first image is always primary
	}
	p.Images = append(p.Images, img)
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "product", p.ID, "Added image to "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) DeleteImage(ctx context.Context, actor domain.Actor, productID, imageID string) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	idx := -1
	for i := range p.Images {
		if p.Images[i].ID == imageID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, apperror.NotFound("Image not found")
	}
	wasPrimary := p.Images[idx].IsPrimary
	p.Images = append(p.Images[:idx], p.Images[idx+1:]...)
	if wasPrimary && len(p.Images) > 0 {
		p.Images[0].IsPrimary = true
	}
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "product", p.ID, "Removed image from "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

// --- variants ---

func (s *Service) AddVariant(ctx context.Context, actor domain.Actor, productID string, req VariantRequest) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	p.Variants = append(p.Variants, domain.ProductVariant{
		ID: id.New(), Name: req.Name, SKU: req.SKU, Price: req.Price, Stock: req.Stock, Weight: req.Weight,
	})
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "product", p.ID, "Added variant to "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) AdjustStock(ctx context.Context, actor domain.Actor, productID, variantID string, req AdjustStockRequest) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	idx := -1
	for i := range p.Variants {
		if p.Variants[i].ID == variantID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, apperror.NotFound("Variant not found")
	}
	before := p.Variants[idx].Stock
	next := before
	if req.Mode == "set" {
		next = req.Quantity
	} else {
		next = before + req.Quantity
	}
	if next < 0 {
		next = 0
	}
	p.Variants[idx].Stock = next
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	summary := fmt.Sprintf("Stock %s → %d (was %d) for %s/%s", req.Mode, next, before, p.Name, p.Variants[idx].Name)
	if req.Reason != "" {
		summary += " — " + req.Reason
	}
	s.audit.Record(ctx, actor, domain.ActionStatusChange, "stock", p.ID, summary)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) UpdateVariant(ctx context.Context, actor domain.Actor, productID, variantID string, req VariantRequest) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	idx := -1
	for i := range p.Variants {
		if p.Variants[i].ID == variantID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, apperror.NotFound("Variant not found")
	}
	p.Variants[idx].Name = req.Name
	p.Variants[idx].SKU = req.SKU
	p.Variants[idx].Price = req.Price
	p.Variants[idx].Stock = req.Stock
	p.Variants[idx].Weight = req.Weight
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "product", p.ID, "Updated variant of "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

func (s *Service) DeleteVariant(ctx context.Context, actor domain.Actor, productID, variantID string) (*domain.Product, error) {
	p, err := s.repo.GetByID(ctx, productID)
	if err != nil {
		return nil, notFound(err)
	}
	idx := -1
	for i := range p.Variants {
		if p.Variants[i].ID == variantID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil, apperror.NotFound("Variant not found")
	}
	p.Variants = append(p.Variants[:idx], p.Variants[idx+1:]...)
	p.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, notFound(err)
	}
	s.audit.Record(ctx, actor, domain.ActionUpdate, "product", p.ID, "Removed variant from "+p.Name)
	_ = s.resolveOne(ctx, p)
	return p, nil
}

// --- helpers ---

func (s *Service) assertCategory(ctx context.Context, categoryID string) error {
	if _, err := s.categories.GetByID(ctx, categoryID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return apperror.Validation("Invalid category", map[string]string{"categoryId": "Category does not exist"})
		}
		return apperror.Internal("Failed to validate category")
	}
	return nil
}

func (s *Service) resolveOne(ctx context.Context, p *domain.Product) error {
	cat, err := s.categories.GetByID(ctx, p.CategoryID)
	if err != nil {
		return nil // tolerate dangling category reference in responses
	}
	p.Category = &domain.CategorySummary{ID: cat.ID, Name: cat.Name, Slug: cat.Slug}
	return nil
}

// ResolveCategories attaches category summaries to a slice of products.
func (s *Service) ResolveCategories(ctx context.Context, items []domain.Product) error {
	cache := map[string]*domain.CategorySummary{}
	for i := range items {
		cid := items[i].CategoryID
		if sum, ok := cache[cid]; ok {
			items[i].Category = sum
			continue
		}
		cat, err := s.categories.GetByID(ctx, cid)
		if err != nil {
			cache[cid] = nil
			continue
		}
		sum := &domain.CategorySummary{ID: cat.ID, Name: cat.Name, Slug: cat.Slug}
		cache[cid] = sum
		items[i].Category = sum
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return apperror.NotFound("Product not found")
	}
	return apperror.Internal("Unexpected error")
}
