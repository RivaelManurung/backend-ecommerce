// Package store provides the single, shared database seed used by every driver
// implementation. This is the ONLY place seed data lives — do not scatter seed
// fixtures elsewhere. The seed is idempotent: if the seed admin already exists
// the whole routine is a no-op, so it is safe to run on every boot.
//
// It produces a production-grade demo dataset: staff + customer accounts, store
// settings, a full beauty catalog (categories, products, variants with weights),
// coupons, moderated reviews, and a spread of historical orders across every
// status so dashboards, reports, and every admin screen have realistic data.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

func daysAgo(now time.Time, n int) time.Time { return now.AddDate(0, 0, -n) }

// Seed populates the store. Idempotent via the seed-admin guard.
func Seed(ctx context.Context, s domain.Store, cfg config.Config) error {
	if _, err := s.Users().GetByEmail(ctx, cfg.SeedAdminEmail); err == nil {
		return nil // already seeded
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	now := time.Now().UTC()

	// Core staff + store settings are always seeded.
	if err := seedStaff(ctx, s, cfg, now); err != nil {
		return err
	}
	if err := seedSettings(ctx, s, now); err != nil {
		return err
	}
	// The rich demo dataset is opt-out (off for tests via SEED_DEMO=false).
	if !cfg.SeedDemo {
		return nil
	}
	if err := seedDemoStaff(ctx, s, now); err != nil {
		return err
	}
	customers, err := seedCustomers(ctx, s, now)
	if err != nil {
		return err
	}
	catIDs, err := seedCategories(ctx, s, now)
	if err != nil {
		return err
	}
	products, err := seedProducts(ctx, s, catIDs, now)
	if err != nil {
		return err
	}
	coupons, err := seedCoupons(ctx, s, now)
	if err != nil {
		return err
	}
	if err := seedReviews(ctx, s, products, customers, now); err != nil {
		return err
	}
	if err := seedOrders(ctx, s, products, customers, coupons, now); err != nil {
		return err
	}
	return nil
}

// ---------------------------------------------------------------------------
// Staff accounts
// ---------------------------------------------------------------------------

func seedStaff(ctx context.Context, s domain.Store, cfg config.Config, now time.Time) error {
	staff := []struct{ name, email, pass, role string }{
		{cfg.SeedAdminName, cfg.SeedAdminEmail, cfg.SeedAdminPassword, domain.RoleAdmin},
		{"Super Admin", cfg.SeedSuperEmail, cfg.SeedSuperPassword, domain.RoleSuperAdmin},
	}
	for _, u := range staff {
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
	return nil
}

// seedDemoStaff adds extra demo staff accounts (part of the demo dataset).
func seedDemoStaff(ctx context.Context, s domain.Store, now time.Time) error {
	hash, err := security.HashPassword("ops12345")
	if err != nil {
		return err
	}
	return s.Users().Create(ctx, &domain.User{
		ID: id.New(), Name: "Dewi Operasional", Email: "ops@veloura.test", PasswordHash: hash,
		Role: domain.RoleAdmin, Active: true, CreatedAt: daysAgo(now, 70), UpdatedAt: now,
	})
}

func seedSettings(ctx context.Context, s domain.Store, now time.Time) error {
	return s.Settings().Upsert(ctx, &domain.Setting{
		ID:          id.New(),
		CompanyName: "Veloura Beauty",
		Tagline:     "Premium Indonesian Beauty Essentials",
		Email:       "hello@veloura.test",
		Phone:       "+62 21 5000 1234",
		WhatsApp:    "+62 812 0000 1234",
		Address:     "Jl. Kebon Sirih No. 17, Jakarta Pusat, Indonesia",
		LogoURL:     "/next.svg",
		Socials:     domain.Socials{Instagram: "veloura.beauty", Tiktok: "veloura.beauty"},
		UpdatedAt:   now,
	})
}

// ---------------------------------------------------------------------------
// Customers
// ---------------------------------------------------------------------------

type seedUser struct {
	id, name, email string
	createdAt       time.Time
}

func seedCustomers(ctx context.Context, s domain.Store, now time.Time) ([]seedUser, error) {
	defs := []struct {
		name, email string
		joinedDays  int
		active      bool
	}{
		{"Putri Lestari", "putri.lestari@example.com", 88, true},
		{"Sari Wahyuni", "sari.wahyuni@example.com", 76, true},
		{"Rina Maharani", "rina.maharani@example.com", 64, true},
		{"Dewi Anggraini", "dewi.anggraini@example.com", 52, true},
		{"Citra Permata", "citra.permata@example.com", 41, true},
		{"Maya Kusuma", "maya.kusuma@example.com", 33, true},
		{"Indah Pratiwi", "indah.pratiwi@example.com", 27, true},
		{"Bunga Saputri", "bunga.saputri@example.com", 19, true},
		{"Nadia Rahmawati", "nadia.rahmawati@example.com", 12, true},
		{"Fitri Handayani", "fitri.handayani@example.com", 8, true},
		{"Aisyah Nurul", "aisyah.nurul@example.com", 4, true},
		{"Bayu Saputra", "bayu.saputra@example.com", 2, true},
		{"Akun Bermasalah", "blocked.user@example.com", 30, false}, // demonstrates a blocked account
	}
	out := make([]seedUser, 0, len(defs))
	for _, d := range defs {
		uid := id.New()
		created := daysAgo(now, d.joinedDays)
		hash, err := security.HashPassword("customer123")
		if err != nil {
			return nil, err
		}
		if err := s.Users().Create(ctx, &domain.User{
			ID: uid, Name: d.name, Email: d.email, PasswordHash: hash,
			Role: domain.RoleCustomer, Active: d.active, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			return nil, err
		}
		out = append(out, seedUser{id: uid, name: d.name, email: d.email, createdAt: created})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Categories
// ---------------------------------------------------------------------------

func seedCategories(ctx context.Context, s domain.Store, now time.Time) (map[string]string, error) {
	defs := []struct {
		name, desc, status string
		order              int
	}{
		{"Skincare", "Serum, pelembap, dan perawatan kulit harian.", domain.CategoryActive, 1},
		{"Lips", "Lip tint, balm, lipstik, dan lip care.", domain.CategoryActive, 2},
		{"Eyes", "Maskara, eyeliner, dan eyeshadow.", domain.CategoryActive, 3},
		{"Complexion", "Cushion, foundation, concealer, dan bedak.", domain.CategoryActive, 4},
		{"Tools", "Kuas, spons, dan aksesori rias.", domain.CategoryActive, 5},
		{"Body Care", "Sabun, lotion, dan perawatan tubuh.", domain.CategoryActive, 6},
		{"Hair Care", "Sampo, kondisioner, dan serum rambut.", domain.CategoryActive, 7},
		{"Fragrance", "Eau de parfum dan body mist.", domain.CategoryInactive, 8},
	}
	ids := make(map[string]string, len(defs))
	for i, c := range defs {
		cid := id.New()
		ids[c.name] = cid
		created := daysAgo(now, 90-i)
		if err := s.Categories().Create(ctx, &domain.Category{
			ID: cid, Name: c.name, Slug: slugFor(c.name), Description: c.desc,
			Status: c.status, SortOrder: c.order, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// ---------------------------------------------------------------------------
// Products
// ---------------------------------------------------------------------------

type variantDef struct {
	name   string
	price  int
	stock  int
	weight int
}

type productDef struct {
	name, cat, desc, status, image string
	price                          int
	variants                       []variantDef
}

// one returns a single "Default" variant for products without options.
func one(price, stock, weight int) []variantDef {
	return []variantDef{{name: "Default", price: price, stock: stock, weight: weight}}
}

func seedProducts(ctx context.Context, s domain.Store, catIDs map[string]string, now time.Time) (map[string]*domain.Product, error) {
	defs := []productDef{
		// --- Skincare ---
		{"Veloura Hydrating Serum", "Skincare", "Serum ringan dengan Hyaluronic Acid untuk hidrasi harian dan kulit tampak sehat bercahaya.", domain.ProductPublished, img("1617897903246-719242758050"), 149000,
			[]variantDef{{"30ml", 149000, 40, 90}, {"50ml", 219000, 25, 130}}},
		{"Veloura Glow Toner", "Skincare", "Toner menyegarkan yang menyiapkan kulit menyerap rangkaian perawatan berikutnya.", domain.ProductPublished, img("1571781926291-c477ebfd024b"), 95000, one(95000, 60, 220)},
		{"Veloura Gentle Cleansing Balm", "Skincare", "Balm pembersih lembut yang melarutkan makeup tanpa membuat kulit kering.", domain.ProductPublished, img("1556228720-195a672e8a03"), 125000, one(125000, 35, 110)},
		{"Veloura Vitamin C Brightening Serum", "Skincare", "Serum vitamin C 10% untuk mencerahkan dan meratakan warna kulit.", domain.ProductPublished, img("1620916566398-39f1143ab7be"), 165000, one(165000, 28, 95)},
		{"Veloura Niacinamide 10% Serum", "Skincare", "Mengontrol minyak dan menyamarkan pori dengan niacinamide + zinc.", domain.ProductPublished, img("1611930022073-b7a4ba5fcccd"), 139000, one(139000, 30, 90)},
		{"Veloura Daily Sunscreen SPF50", "Skincare", "Sunscreen ringan SPF50 PA++++ tanpa whitecast, cocok untuk harian.", domain.ProductPublished, img("1556228578-8c89e6adf883"), 119000, one(119000, 50, 80)},
		{"Veloura Night Repair Cream", "Skincare", "Krim malam perbaikan intensif dengan peptida dan ceramide.", domain.ProductDraft, img("1625772452859-1c03d5bf1137"), 209000, one(209000, 0, 120)},
		{"Veloura Aqua Moisturizer", "Skincare", "Pelembap gel berbasis air untuk kulit kombinasi.", domain.ProductPublished, img("1612817288484-6f916006741a"), 109000, one(109000, 44, 100)},

		// --- Lips ---
		{"Veloura Lip Tint", "Lips", "Lip tint natural dengan hasil akhir lembut dan warna tahan lama.", domain.ProductPublished, img("1586495777744-4413f21062fa"), 89000,
			[]variantDef{{"Rose", 89000, 38, 18}, {"Coral", 89000, 22, 18}, {"Brick", 89000, 14, 18}}},
		{"Veloura Velvet Matte Lipstick", "Lips", "Lipstik matte creamy yang nyaman dengan pigmentasi penuh.", domain.ProductPublished, img("1610705267928-1b9f2fa7f1c5"), 109000,
			[]variantDef{{"Nude Beige", 109000, 30, 22}, {"Mauve", 109000, 26, 22}, {"Ruby Red", 109000, 18, 22}}},
		{"Veloura Glow Lip Oil", "Lips", "Lip oil melembapkan dengan kilau juicy dan sentuhan warna.", domain.ProductPublished, img("1631214540242-3cd8c4b0b3f0"), 99000,
			[]variantDef{{"Clear", 99000, 33, 20}, {"Pink", 99000, 21, 20}}},
		{"Veloura Lip Sleeping Mask", "Lips", "Masker bibir malam yang melembapkan intensif.", domain.ProductPublished, img("1599733589046-75e8e7d99e0a"), 95000, one(95000, 40, 25)},

		// --- Eyes ---
		{"Veloura Define Mascara", "Eyes", "Maskara volumizing untuk bulu mata tebal dan terangkat sepanjang hari.", domain.ProductPublished, img("1596462502278-27bfdc403348"), 119000, one(119000, 36, 30)},
		{"Veloura Precision Eyeliner", "Eyes", "Eyeliner presisi tahan air dengan ujung fleksibel.", domain.ProductPublished, img("1512496015851-a90fb38ba796"), 79000,
			[]variantDef{{"Black", 79000, 48, 15}, {"Brown", 79000, 24, 15}}},
		{"Veloura Soft Glam Palette", "Eyes", "Palet eyeshadow warna netral hangat untuk tampilan sehari-hari hingga glam.", domain.ProductPublished, img("1596704017254-9b121068fb31"), 199000, one(199000, 20, 180)},
		{"Veloura Brow Pencil", "Eyes", "Pensil alis dua ujung dengan sikat spoolie.", domain.ProductPublished, img("1583241800698-e8ab01830a07"), 69000,
			[]variantDef{{"Dark Brown", 69000, 40, 12}, {"Grey Brown", 69000, 22, 12}}},

		// --- Complexion ---
		{"Veloura Velvet Cushion", "Complexion", "Cushion buildable dengan hasil velvet dan perlindungan SPF.", domain.ProductPublished, img("1522335789203-aabd1fc54bc9"), 175000,
			[]variantDef{{"01 Light", 175000, 26, 60}, {"02 Natural", 175000, 30, 60}, {"03 Sand", 175000, 16, 60}}},
		{"Veloura Radiant Foundation", "Complexion", "Foundation ringan dengan hasil radiant dan coverage medium.", domain.ProductPublished, img("1631729371254-42c2892f0e6e"), 189000,
			[]variantDef{{"Porcelain", 189000, 22, 70}, {"Beige", 189000, 28, 70}, {"Honey", 189000, 12, 70}}},
		{"Veloura Stay-All-Day Setting Spray", "Complexion", "Setting spray yang mengunci makeup agar tahan lama dan tetap segar.", domain.ProductPublished, img("1567721913486-6585f069b332"), 135000, one(135000, 38, 160)},
		{"Veloura Blur Loose Powder", "Complexion", "Bedak tabur halus untuk mengunci base tanpa efek kering.", domain.ProductPublished, img("1631730359585-38a4935cbec4"), 139000,
			[]variantDef{{"Translucent", 139000, 34, 90}, {"Honey", 139000, 18, 90}}},
		{"Veloura Skin Tint Concealer", "Complexion", "Concealer ringan dengan coverage natural.", domain.ProductPublished, img("1599305445671-ac291c95aaa9"), 99000,
			[]variantDef{{"Fair", 99000, 30, 20}, {"Medium", 99000, 24, 20}}},

		// --- Tools ---
		{"Veloura Blending Brush", "Tools", "Kuas sintetis lembut untuk membaurkan base dengan mulus.", domain.ProductPublished, img("1598440947619-2c35fc9aa908"), 99000, one(99000, 50, 40)},
		{"Veloura Pro Brush Set", "Tools", "Set kuas esensial untuk wajah dan mata dengan bulu premium.", domain.ProductPublished, img("1522338242992-e1a54906a8da"), 159000, one(159000, 24, 280)},
		{"Veloura Beauty Sponge", "Tools", "Spons rias serbaguna untuk hasil flawless.", domain.ProductPublished, img("1512496015851-a90fb38ba796"), 49000,
			[]variantDef{{"Pink", 49000, 60, 25}, {"Mint", 49000, 42, 25}}},

		// --- Body Care ---
		{"Veloura Body Lotion", "Body Care", "Lotion melembapkan dengan aroma lembut tahan lama.", domain.ProductPublished, img("1556228578-8c89e6adf883"), 89000,
			[]variantDef{{"200ml", 89000, 40, 230}, {"400ml", 149000, 22, 430}}},
		{"Veloura Gentle Body Wash", "Body Care", "Sabun cair lembut dengan busa creamy.", domain.ProductPublished, img("1600857062241-98e5dba7f214"), 79000, one(79000, 36, 320)},
		{"Veloura Hand Cream", "Body Care", "Krim tangan cepat meresap, tidak lengket.", domain.ProductPublished, img("1556228453-efd6c1ff04f6"), 55000, one(55000, 55, 60)},

		// --- Hair Care ---
		{"Veloura Repair Shampoo", "Hair Care", "Sampo perbaikan untuk rambut kering dan rusak.", domain.ProductPublished, img("1626120032630-b51c96a544f5"), 95000, one(95000, 30, 350)},
		{"Veloura Smooth Conditioner", "Hair Care", "Kondisioner pelembut untuk rambut halus dan mudah diatur.", domain.ProductPublished, img("1631729371254-42c2892f0e6e"), 95000, one(95000, 28, 350)},
		{"Veloura Hair Serum", "Hair Care", "Serum rambut anti-frizz dengan argan oil.", domain.ProductPublished, img("1599733589046-75e8e7d99e0a"), 109000, one(109000, 26, 80)},

		// --- Fragrance (category inactive, some archived) ---
		{"Veloura Eau de Parfum Rose", "Fragrance", "Parfum floral dengan sentuhan rose dan musk.", domain.ProductPublished, img("1541643600914-78b084683601"), 249000, one(249000, 18, 250)},
		{"Veloura Classic Gloss", "Lips", "Lip gloss klasik (sudah tidak diproduksi).", domain.ProductArchived, img("1586495777744-4413f21062fa"), 79000, one(79000, 0, 18)},
	}

	out := make(map[string]*domain.Product, len(defs))
	for i, d := range defs {
		created := daysAgo(now, 80-i*2)
		variants := make([]domain.ProductVariant, 0, len(d.variants))
		for vi, v := range d.variants {
			variants = append(variants, domain.ProductVariant{
				ID: id.New(), Name: v.name, SKU: skuFor(d.name, vi), Price: v.price, Stock: v.stock, Weight: v.weight,
			})
		}
		p := &domain.Product{
			ID:          id.New(),
			Name:        d.name,
			Slug:        slugFor(d.name),
			CategoryID:  catIDs[d.cat],
			Description: d.desc,
			Status:      d.status,
			BasePrice:   d.price,
			Currency:    "IDR",
			Images:      []domain.ProductImage{{ID: id.New(), URL: d.image, Alt: d.name, IsPrimary: true, SortOrder: 1}},
			Variants:    variants,
			CreatedAt:   created,
			UpdatedAt:   created,
		}
		if err := s.Products().Create(ctx, p); err != nil {
			return nil, err
		}
		out[d.name] = p
	}
	return out, nil
}

func skuFor(name string, variantIdx int) string {
	base := strings.ToUpper(slugFor(name))
	base = strings.ReplaceAll(base, "-", "")
	if len(base) > 6 {
		base = base[:6]
	}
	return fmt.Sprintf("VLR-%s-%02d", base, variantIdx+1)
}

// ---------------------------------------------------------------------------
// Coupons
// ---------------------------------------------------------------------------

func seedCoupons(ctx context.Context, s domain.Store, now time.Time) (map[string]*domain.Coupon, error) {
	in30 := now.AddDate(0, 0, 30)
	yesterday := daysAgo(now, 1)
	defs := []domain.Coupon{
		{Code: "WELCOME10", Type: domain.CouponPercent, Value: 10, MinSpend: 0, MaxDiscount: 50000, UsageLimit: 0, Active: true},
		{Code: "HEMAT25K", Type: domain.CouponFixed, Value: 25000, MinSpend: 150000, Active: true},
		{Code: "GLOWUP15", Type: domain.CouponPercent, Value: 15, MinSpend: 200000, MaxDiscount: 75000, UsageLimit: 100, UsedCount: 12, Active: true},
		{Code: "FLASH20", Type: domain.CouponPercent, Value: 20, MinSpend: 100000, MaxDiscount: 60000, Active: true, StartsAt: &now, EndsAt: &in30},
		{Code: "BIGSPENDER", Type: domain.CouponFixed, Value: 100000, MinSpend: 500000, UsageLimit: 50, UsedCount: 3, Active: true},
		{Code: "EXPIRED5", Type: domain.CouponPercent, Value: 5, Active: false, EndsAt: &yesterday},
	}
	out := make(map[string]*domain.Coupon, len(defs))
	for i := range defs {
		c := defs[i]
		c.ID = id.New()
		c.CreatedAt = daysAgo(now, 60-i*5)
		c.UpdatedAt = c.CreatedAt
		if err := s.Coupons().Create(ctx, &c); err != nil {
			return nil, err
		}
		out[c.Code] = &c
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Reviews
// ---------------------------------------------------------------------------

func seedReviews(ctx context.Context, s domain.Store, products map[string]*domain.Product, customers []seedUser, now time.Time) error {
	type rdef struct {
		product string
		custIdx int
		rating  int
		comment string
		status  string
		daysAgo int
	}
	defs := []rdef{
		{"Veloura Hydrating Serum", 0, 5, "Hidrasinya juara, kulit langsung kenyal. Repurchase!", domain.ReviewApproved, 40},
		{"Veloura Hydrating Serum", 3, 4, "Bagus, ringan di kulit. Bintang 4 karena botolnya agak kecil.", domain.ReviewApproved, 22},
		{"Veloura Glow Toner", 1, 5, "Seger banget dipakai pagi-pagi, gak bikin ketarik.", domain.ReviewApproved, 35},
		{"Veloura Daily Sunscreen SPF50", 2, 5, "No whitecast, cocok buat dipakai harian. Recommended.", domain.ReviewApproved, 18},
		{"Veloura Daily Sunscreen SPF50", 5, 4, "Enak dipakai, cuma reapply-nya agak susah.", domain.ReviewApproved, 9},
		{"Veloura Vitamin C Brightening Serum", 4, 5, "Setelah 2 minggu kulit lebih cerah, suka!", domain.ReviewApproved, 14},
		{"Veloura Lip Tint", 6, 5, "Warnanya cantik dan tahan lama, gak bikin bibir kering.", domain.ReviewApproved, 28},
		{"Veloura Lip Tint", 8, 3, "Warnanya oke tapi cepet pudar setelah makan.", domain.ReviewApproved, 11},
		{"Veloura Velvet Matte Lipstick", 7, 5, "Matte tapi nyaman, gak crack. Mauve-nya favorit.", domain.ReviewApproved, 25},
		{"Veloura Soft Glam Palette", 9, 5, "Pigmentasi bagus, warnanya wearable semua.", domain.ReviewApproved, 16},
		{"Veloura Velvet Cushion", 1, 4, "Coverage medium, finish velvet. Shade 02 pas di aku.", domain.ReviewApproved, 20},
		{"Veloura Radiant Foundation", 3, 5, "Glowing dan ringan, tahan seharian.", domain.ReviewApproved, 7},
		{"Veloura Pro Brush Set", 10, 5, "Kuasnya lembut, worth it banget harganya.", domain.ReviewApproved, 5},
		{"Veloura Body Lotion", 2, 4, "Wanginya lembut, cepet meresap.", domain.ReviewApproved, 13},
		{"Veloura Repair Shampoo", 4, 4, "Rambut lebih lembut, tapi wanginya kurang awet.", domain.ReviewApproved, 10},
		// pending moderation
		{"Veloura Define Mascara", 5, 5, "Maskaranya bikin bulu mata lentik, suka!", domain.ReviewPending, 2},
		{"Veloura Glow Lip Oil", 6, 4, "Lembap dan glossy, gak lengket.", domain.ReviewPending, 1},
		{"Veloura Niacinamide 10% Serum", 7, 5, "Pori-pori keliatan lebih halus.", domain.ReviewPending, 1},
		// rejected (spam/abusive example)
		{"Veloura Hand Cream", 8, 1, "PROMO MURAH KLIK LINK DI BIO!!!", domain.ReviewRejected, 3},
	}
	for _, d := range defs {
		p := products[d.product]
		if p == nil || d.custIdx >= len(customers) {
			continue
		}
		cust := customers[d.custIdx]
		created := daysAgo(now, d.daysAgo)
		if err := s.Reviews().Create(ctx, &domain.Review{
			ID: id.New(), ProductID: p.ID, UserID: cust.id, AuthorName: cust.name,
			Rating: d.rating, Comment: d.comment, Status: d.status,
			CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Orders
// ---------------------------------------------------------------------------

var paidStatuses = map[string]bool{
	domain.OrderPaid: true, domain.OrderProcessing: true, domain.OrderShipped: true,
	domain.OrderDelivered: true, domain.OrderCompleted: true,
}

type orderLine struct {
	product  string
	variant  int
	quantity int
}

type orderDef struct {
	custIdx  int
	lines    []orderLine
	status   string
	daysAgo  int
	coupon   *domain.Coupon
	courier  string
	awb      string
	province string
	city     string
}

func seedOrders(ctx context.Context, s domain.Store, products map[string]*domain.Product, customers []seedUser, coupons map[string]*domain.Coupon, now time.Time) error {
	defs := []orderDef{
		{0, []orderLine{{"Veloura Hydrating Serum", 0, 2}, {"Veloura Glow Toner", 0, 1}}, domain.OrderCompleted, 38, coupons["WELCOME10"], "JNE", "JP4821007711", "DKI Jakarta", "Jakarta Selatan"},
		{1, []orderLine{{"Veloura Velvet Cushion", 1, 1}, {"Veloura Define Mascara", 0, 1}}, domain.OrderDelivered, 21, nil, "J&T", "JT9930221144", "Jawa Barat", "Bandung"},
		{2, []orderLine{{"Veloura Daily Sunscreen SPF50", 0, 3}}, domain.OrderShipped, 6, nil, "SiCepat", "SC1029384756", "Jawa Tengah", "Semarang"},
		{3, []orderLine{{"Veloura Radiant Foundation", 1, 1}, {"Veloura Blur Loose Powder", 0, 1}}, domain.OrderProcessing, 3, coupons["HEMAT25K"], "JNE", "", "DKI Jakarta", "Jakarta Barat"},
		{4, []orderLine{{"Veloura Vitamin C Brightening Serum", 0, 2}}, domain.OrderPaid, 1, nil, "J&T", "", "DI Yogyakarta", "Yogyakarta"},
		{5, []orderLine{{"Veloura Lip Tint", 0, 1}, {"Veloura Glow Lip Oil", 0, 1}}, domain.OrderPending, 0, nil, "JNE", "", "Jawa Timur", "Surabaya"},
		{6, []orderLine{{"Veloura Pro Brush Set", 0, 1}, {"Veloura Beauty Sponge", 0, 2}}, domain.OrderCompleted, 30, coupons["GLOWUP15"], "JNE", "JP5567881209", "Banten", "Tangerang"},
		{7, []orderLine{{"Veloura Soft Glam Palette", 0, 1}}, domain.OrderDelivered, 17, nil, "SiCepat", "SC7788990011", "DKI Jakarta", "Jakarta Timur"},
		{8, []orderLine{{"Veloura Body Lotion", 1, 2}, {"Veloura Hand Cream", 0, 1}}, domain.OrderCompleted, 24, nil, "J&T", "JT1122334455", "Jawa Barat", "Bekasi"},
		{9, []orderLine{{"Veloura Velvet Matte Lipstick", 2, 1}}, domain.OrderCancelled, 12, nil, "JNE", "", "Sumatra Utara", "Medan"},
		{0, []orderLine{{"Veloura Repair Shampoo", 0, 1}, {"Veloura Smooth Conditioner", 0, 1}, {"Veloura Hair Serum", 0, 1}}, domain.OrderShipped, 5, coupons["FLASH20"], "SiCepat", "SC3344556677", "DKI Jakarta", "Jakarta Selatan"},
		{1, []orderLine{{"Veloura Eau de Parfum Rose", 0, 1}}, domain.OrderDelivered, 9, nil, "JNE", "JP9988776655", "Jawa Barat", "Bandung"},
		{10, []orderLine{{"Veloura Aqua Moisturizer", 0, 1}, {"Veloura Niacinamide 10% Serum", 0, 1}}, domain.OrderPaid, 2, nil, "J&T", "", "Bali", "Denpasar"},
		{11, []orderLine{{"Veloura Skin Tint Concealer", 0, 2}}, domain.OrderPending, 0, nil, "JNE", "", "Sulawesi Selatan", "Makassar"},
	}

	courierETA := map[string]string{"JNE": "2-3 hari", "J&T": "3-4 hari", "SiCepat": "1-3 hari"}

	for i, d := range defs {
		if d.custIdx >= len(customers) {
			continue
		}
		cust := customers[d.custIdx]
		created := daysAgo(now, d.daysAgo)

		items := make([]domain.OrderItem, 0, len(d.lines))
		subtotal := 0
		for _, ln := range d.lines {
			p := products[ln.product]
			if p == nil || ln.variant >= len(p.Variants) {
				continue
			}
			v := p.Variants[ln.variant]
			price := v.Price
			if price == 0 {
				price = p.BasePrice
			}
			lineTotal := price * ln.quantity
			subtotal += lineTotal
			items = append(items, domain.OrderItem{
				ProductID: p.ID, VariantID: v.ID, Slug: p.Slug, Name: p.Name,
				VariantName: v.Name, Image: primaryImageURL(p), Price: price,
				Quantity: ln.quantity, LineTotal: lineTotal,
			})
		}
		if len(items) == 0 {
			continue
		}

		discount, couponCode := 0, ""
		if d.coupon != nil && subtotal >= d.coupon.MinSpend {
			discount = couponDiscount(d.coupon, subtotal)
			couponCode = d.coupon.Code
		}
		shipping := []int{9000, 18000, 20000, 30000}[i%4]
		total := subtotal - discount + shipping

		oid := id.New()
		order := &domain.Order{
			ID:          oid,
			OrderNumber: orderNumberFor(oid, created),
			UserID:      cust.id,
			Items:       items,
			Address: domain.ShippingAddress{
				FullName: cust.name, Phone: "0812" + oid[:8], Address: "Jl. Melati No. " + fmt.Sprint(i+1),
				Province: d.province, City: d.city, PostalCode: "10110", Notes: "",
			},
			Status:        d.status,
			Subtotal:      subtotal,
			Discount:      discount,
			CouponCode:    couponCode,
			ShippingCost:  shipping,
			Total:         total,
			PaymentMethod: "bank",
			Shipment:      domain.Shipment{Courier: d.courier, Service: "REG", ETA: courierETA[d.courier], TrackingNumber: d.awb},
			Payment:       domain.Payment{Provider: "manual", Status: domain.PaymentUnpaid, Reference: oid},
			Currency:      "IDR",
			CreatedAt:     created,
			UpdatedAt:     created,
		}
		if paidStatuses[d.status] {
			paidAt := created.Add(2 * time.Hour)
			order.Payment.Status = domain.PaymentPaid
			order.Payment.PaidAt = &paidAt
		}
		if err := s.Orders().Create(ctx, order); err != nil {
			return err
		}
	}
	return nil
}

func couponDiscount(c *domain.Coupon, subtotal int) int {
	d := 0
	switch c.Type {
	case domain.CouponPercent:
		d = subtotal * c.Value / 100
		if c.MaxDiscount > 0 && d > c.MaxDiscount {
			d = c.MaxDiscount
		}
	case domain.CouponFixed:
		d = c.Value
	}
	if d > subtotal {
		d = subtotal
	}
	return d
}

func primaryImageURL(p *domain.Product) string {
	for _, im := range p.Images {
		if im.IsPrimary {
			return im.URL
		}
	}
	if len(p.Images) > 0 {
		return p.Images[0].URL
	}
	return ""
}

func orderNumberFor(oid string, created time.Time) string {
	short := oid
	if len(short) > 6 {
		short = short[:6]
	}
	return "EK-" + created.Format("20060102") + "-" + strings.ToUpper(short)
}
