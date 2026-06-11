// Package store provides shared seeding used by every driver implementation.
package store

import (
	"context"
	"errors"
	"time"

	"e-katalog/backend/internal/config"
	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/security"
	"e-katalog/backend/internal/pkg/slugger"
)

func slugFor(name string) string { return slugger.Slugify(name) }

// img builds a real product photo URL (Unsplash CDN) from a photo id so the
// public catalog shows actual products instead of placeholder illustrations.
func img(photoID string) string {
	return "https://images.unsplash.com/photo-" + photoID + "?auto=format&fit=crop&w=900&q=80"
}

// Seed idempotently populates a store with the seed admin accounts, a default
// settings document, and a small set of demo categories/products. It is safe
// to call on every boot: if the seed admin already exists it does nothing.
func Seed(ctx context.Context, s domain.Store, cfg config.Config) error {
	if _, err := s.Users().GetByEmail(ctx, cfg.SeedAdminEmail); err == nil {
		return nil // already seeded
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	now := time.Now().UTC()

	// --- users ---
	users := []struct {
		name, email, pass, role string
	}{
		{cfg.SeedAdminName, cfg.SeedAdminEmail, cfg.SeedAdminPassword, domain.RoleAdmin},
		{"Super Admin", cfg.SeedSuperEmail, cfg.SeedSuperPassword, domain.RoleSuperAdmin},
	}
	for _, u := range users {
		hash, err := security.HashPassword(u.pass)
		if err != nil {
			return err
		}
		if err := s.Users().Create(ctx, &domain.User{
			ID: id.New(), Name: u.name, Email: u.email, PasswordHash: hash,
			Role: u.role, Active: true, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
	}

	// --- settings ---
	if err := s.Settings().Upsert(ctx, &domain.Setting{
		ID:          id.New(),
		CompanyName: "Veloura Beauty",
		Tagline:     "Premium Indonesian Beauty Essentials",
		Email:       "hello@veloura.test",
		Phone:       "+62 21 5000 1234",
		WhatsApp:    "+62 812 0000 1234",
		Address:     "Jl. Catalog No. 1, Jakarta, Indonesia",
		LogoURL:     "/next.svg",
		Socials:     domain.Socials{Instagram: "veloura.beauty", Tiktok: "veloura.beauty"},
		UpdatedAt:   now,
	}); err != nil {
		return err
	}

	// --- categories ---
	catDefs := []struct {
		name, desc, status string
		order              int
	}{
		{"Skincare", "Serums, moisturizers and treatments.", domain.CategoryActive, 1},
		{"Lips", "Lip tints, balms and lipsticks.", domain.CategoryActive, 2},
		{"Eyes", "Mascaras, liners and eyeshadow.", domain.CategoryActive, 3},
		{"Complexion", "Cushions, foundations and concealers.", domain.CategoryActive, 4},
		{"Tools", "Brushes, sponges and accessories.", domain.CategoryActive, 5},
		{"Fragrance", "Eau de parfum and body mists.", domain.CategoryInactive, 6},
	}
	catIDs := make(map[string]string, len(catDefs))
	for i, c := range catDefs {
		cid := id.New()
		catIDs[c.name] = cid
		created := now.Add(-time.Duration(len(catDefs)-i) * time.Hour)
		if err := s.Categories().Create(ctx, &domain.Category{
			ID: cid, Name: c.name, Slug: slugFor(c.name), Description: c.desc,
			Status: c.status, SortOrder: c.order, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			return err
		}
	}

	// --- products ---
	prodDefs := []struct {
		name, cat, desc, status string
		price                   int
		image                   string
	}{
		{"Veloura Hydrating Serum", "Skincare", "Serum ringan dengan Hyaluronic Acid untuk hidrasi harian dan kulit tampak sehat bercahaya.", domain.ProductPublished, 149000, img("1617897903246-719242758050")},
		{"Veloura Glow Toner", "Skincare", "Toner menyegarkan yang menyiapkan kulit menyerap rangkaian perawatan berikutnya.", domain.ProductPublished, 95000, img("1571781926291-c477ebfd024b")},
		{"Veloura Gentle Cleansing Balm", "Skincare", "Balm pembersih lembut yang melarutkan makeup tanpa membuat kulit kering.", domain.ProductPublished, 125000, img("1556228720-195a672e8a03")},
		{"Veloura Lip Tint", "Lips", "Lip tint natural dengan hasil akhir lembut dan warna tahan lama.", domain.ProductPublished, 89000, img("1586495777744-4413f21062fa")},
		{"Veloura Velvet Matte Lipstick", "Lips", "Lipstik matte creamy yang nyaman dengan pigmentasi penuh.", domain.ProductPublished, 109000, img("1610705267928-1b9f2fa7f1c5")},
		{"Veloura Glow Lip Oil", "Lips", "Lip oil melembapkan dengan kilau juicy dan sentuhan warna.", domain.ProductPublished, 99000, img("1586495777744-4413f21062fa")},
		{"Veloura Define Mascara", "Eyes", "Maskara volumizing untuk bulu mata tebal dan terangkat sepanjang hari.", domain.ProductPublished, 119000, img("1596462502278-27bfdc403348")},
		{"Veloura Precision Eyeliner", "Eyes", "Eyeliner presisi tahan air dengan ujung fleksibel untuk garis tipis hingga bold.", domain.ProductPublished, 79000, img("1512496015851-a90fb38ba796")},
		{"Veloura Soft Glam Palette", "Eyes", "Palet eyeshadow warna netral hangat untuk tampilan sehari-hari hingga glam.", domain.ProductPublished, 199000, img("1596704017254-9b121068fb31")},
		{"Veloura Velvet Cushion", "Complexion", "Cushion buildable dengan hasil velvet dan perlindungan SPF.", domain.ProductPublished, 175000, img("1522335789203-aabd1fc54bc9")},
		{"Veloura Radiant Foundation", "Complexion", "Foundation ringan dengan hasil radiant dan coverage medium yang nyaman.", domain.ProductPublished, 189000, img("1620916566398-39f1143ab7be")},
		{"Veloura Stay-All-Day Setting Spray", "Complexion", "Setting spray yang mengunci makeup agar tahan lama dan tetap segar.", domain.ProductPublished, 135000, img("1631729371254-42c2892f0e6e")},
		{"Veloura Blur Loose Powder", "Complexion", "Bedak tabur halus untuk mengunci base tanpa efek kering.", domain.ProductPublished, 139000, img("1567721913486-6585f069b332")},
		{"Veloura Blending Brush", "Tools", "Kuas sintetis lembut untuk membaurkan base dengan mulus.", domain.ProductPublished, 99000, img("1598440947619-2c35fc9aa908")},
		{"Veloura Pro Brush Set", "Tools", "Set kuas esensial untuk wajah dan mata dengan bulu premium.", domain.ProductPublished, 159000, img("1631730359585-38a4935cbec4")},
		{"Veloura Night Repair Cream", "Skincare", "Krim malam perbaikan intensif (segera hadir).", domain.ProductDraft, 209000, img("1625772452859-1c03d5bf1137")},
		{"Veloura Classic Gloss", "Lips", "Lip gloss klasik (sudah tidak diproduksi).", domain.ProductArchived, 79000, img("1586495777744-4413f21062fa")},
	}
	for i, p := range prodDefs {
		created := now.Add(-time.Duration(len(prodDefs)-i) * 30 * time.Minute)
		if err := s.Products().Create(ctx, &domain.Product{
			ID:          id.New(),
			Name:        p.name,
			Slug:        slugFor(p.name),
			CategoryID:  catIDs[p.cat],
			Description: p.desc,
			Status:      p.status,
			BasePrice:   p.price,
			Currency:    "IDR",
			Images:      []domain.ProductImage{{ID: id.New(), URL: p.image, Alt: p.name, IsPrimary: true, SortOrder: 1}},
			Variants: []domain.ProductVariant{
				{ID: id.New(), Name: "Default", SKU: "", Price: p.price, Stock: 25},
			},
			CreatedAt: created,
			UpdatedAt: created,
		}); err != nil {
			return err
		}
	}

	return nil
}
