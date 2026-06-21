package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"e-katalog/backend/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// mapErr converts pgx "no rows" into the domain sentinel.
func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// page renders LIMIT/OFFSET (ints are safe to inline).
func page(limit, offset int) string {
	out := ""
	if limit > 0 {
		out += fmt.Sprintf(" LIMIT %d", limit)
	}
	if offset > 0 {
		out += fmt.Sprintf(" OFFSET %d", offset)
	}
	return out
}

// ---------- users ----------

type userRepo struct{ pool *pgxpool.Pool }

func (r *userRepo) Create(ctx context.Context, u *domain.User) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO users (id, name, email, password_hash, role, active, reset_hash, reset_expiry, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		u.ID, u.Name, u.Email, u.PasswordHash, u.Role, u.Active, u.ResetHash, u.ResetExpiry, u.CreatedAt, u.UpdatedAt)
	return err
}

func (r *userRepo) Update(ctx context.Context, u *domain.User) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET name=$2, email=$3, password_hash=$4, role=$5, active=$6, reset_hash=$7, reset_expiry=$8, updated_at=$9 WHERE id=$1`,
		u.ID, u.Name, u.Email, u.PasswordHash, u.Role, u.Active, u.ResetHash, u.ResetExpiry, u.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanUser(row pgx.Row) (*domain.User, error) {
	var u domain.User
	if err := row.Scan(&u.ID, &u.Name, &u.Email, &u.PasswordHash, &u.Role, &u.Active, &u.ResetHash, &u.ResetExpiry, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &u, nil
}

const userCols = `id, name, email, password_hash, role, active, reset_hash, reset_expiry, created_at, updated_at`

func (r *userRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	return scanUser(r.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id))
}

func (r *userRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	return scanUser(r.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email=$1`, email))
}

func (r *userRepo) List(ctx context.Context, f domain.UserListFilter) ([]domain.User, int, error) {
	var where []string
	var args []any
	if f.Role != "" {
		args = append(args, f.Role)
		where = append(where, fmt.Sprintf("role=$%d", len(args)))
	}
	if len(f.Roles) > 0 {
		args = append(args, f.Roles)
		where = append(where, fmt.Sprintf("role = ANY($%d)", len(args)))
	}
	if f.Active != nil {
		args = append(args, *f.Active)
		where = append(where, fmt.Sprintf("active=$%d", len(args)))
	}
	if f.Search != "" {
		args = append(args, like(f.Search))
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR email ILIKE $%d)", len(args), len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM users`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := `SELECT ` + userCols + ` FROM users` + clause + ` ORDER BY created_at DESC` + page(f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *u)
	}
	return items, total, rows.Err()
}

// ---------- categories ----------

type categoryRepo struct{ pool *pgxpool.Pool }

const catCols = `id, name, slug, description, status, sort_order, created_at, updated_at`

func scanCategory(row pgx.Row) (*domain.Category, error) {
	var c domain.Category
	if err := row.Scan(&c.ID, &c.Name, &c.Slug, &c.Description, &c.Status, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *categoryRepo) Create(ctx context.Context, c *domain.Category) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO categories (`+catCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		c.ID, c.Name, c.Slug, c.Description, c.Status, c.SortOrder, c.CreatedAt, c.UpdatedAt)
	return err
}

func (r *categoryRepo) Update(ctx context.Context, c *domain.Category) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE categories SET name=$2, slug=$3, description=$4, status=$5, sort_order=$6, updated_at=$7 WHERE id=$1`,
		c.ID, c.Name, c.Slug, c.Description, c.Status, c.SortOrder, c.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *categoryRepo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM categories WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *categoryRepo) GetByID(ctx context.Context, id string) (*domain.Category, error) {
	return scanCategory(r.pool.QueryRow(ctx, `SELECT `+catCols+` FROM categories WHERE id=$1`, id))
}

func (r *categoryRepo) GetBySlug(ctx context.Context, slug string) (*domain.Category, error) {
	return scanCategory(r.pool.QueryRow(ctx, `SELECT `+catCols+` FROM categories WHERE slug=$1`, slug))
}

func (r *categoryRepo) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM categories WHERE slug=$1 AND ($2='' OR id<>$2))`,
		slug, excludeID).Scan(&exists)
	return exists, err
}

func (r *categoryRepo) List(ctx context.Context, f domain.CategoryFilter) ([]domain.Category, int, error) {
	var where []string
	var args []any
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	if f.Search != "" {
		args = append(args, like(f.Search))
		where = append(where, fmt.Sprintf("name ILIKE $%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM categories`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sortCol := "created_at"
	switch f.Sort {
	case "name":
		sortCol = "name"
	case "sortOrder":
		sortCol = "sort_order"
	}
	q := `SELECT ` + catCols + ` FROM categories` + clause +
		fmt.Sprintf(" ORDER BY %s %s", sortCol, orderDir(f.Order, false)) + page(f.Limit, f.Offset)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Category, 0)
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *c)
	}
	return items, total, rows.Err()
}

func (r *categoryRepo) Count(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM categories`).Scan(&n)
	return n, err
}

// ---------- products ----------

type productRepo struct{ pool *pgxpool.Pool }

const prodCols = `id, name, slug, category_id, description, status, base_price, currency, images, variants, created_at, updated_at`

func scanProduct(row pgx.Row) (*domain.Product, error) {
	var p domain.Product
	var images, variants []byte
	if err := row.Scan(&p.ID, &p.Name, &p.Slug, &p.CategoryID, &p.Description, &p.Status,
		&p.BasePrice, &p.Currency, &images, &variants, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	p.Images = []domain.ProductImage{}
	p.Variants = []domain.ProductVariant{}
	if len(images) > 0 {
		_ = json.Unmarshal(images, &p.Images)
	}
	if len(variants) > 0 {
		_ = json.Unmarshal(variants, &p.Variants)
	}
	return &p, nil
}

func (r *productRepo) Create(ctx context.Context, p *domain.Product) error {
	images, _ := json.Marshal(p.Images)
	variants, _ := json.Marshal(p.Variants)
	_, err := r.pool.Exec(ctx,
		`INSERT INTO products (id, name, slug, category_id, description, status, base_price, currency, images, variants, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$12)`,
		p.ID, p.Name, p.Slug, p.CategoryID, p.Description, p.Status, p.BasePrice, p.Currency,
		string(images), string(variants), p.CreatedAt, p.UpdatedAt)
	return err
}

func (r *productRepo) Update(ctx context.Context, p *domain.Product) error {
	images, _ := json.Marshal(p.Images)
	variants, _ := json.Marshal(p.Variants)
	tag, err := r.pool.Exec(ctx,
		`UPDATE products SET name=$2, slug=$3, category_id=$4, description=$5, status=$6,
		 base_price=$7, currency=$8, images=$9::jsonb, variants=$10::jsonb, updated_at=$11 WHERE id=$1`,
		p.ID, p.Name, p.Slug, p.CategoryID, p.Description, p.Status, p.BasePrice, p.Currency,
		string(images), string(variants), p.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *productRepo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *productRepo) GetByID(ctx context.Context, id string) (*domain.Product, error) {
	return scanProduct(r.pool.QueryRow(ctx, `SELECT `+prodCols+` FROM products WHERE id=$1`, id))
}

func (r *productRepo) GetBySlug(ctx context.Context, slug string) (*domain.Product, error) {
	return scanProduct(r.pool.QueryRow(ctx, `SELECT `+prodCols+` FROM products WHERE slug=$1`, slug))
}

func (r *productRepo) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM products WHERE slug=$1 AND ($2='' OR id<>$2))`,
		slug, excludeID).Scan(&exists)
	return exists, err
}

func (r *productRepo) List(ctx context.Context, f domain.ProductFilter) ([]domain.Product, int, error) {
	var where []string
	var args []any
	if f.OnlyPublished {
		args = append(args, domain.ProductPublished)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	} else if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	if f.CategoryID != "" {
		args = append(args, f.CategoryID)
		where = append(where, fmt.Sprintf("category_id=$%d", len(args)))
	}
	if f.Search != "" {
		args = append(args, like(f.Search))
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR description ILIKE $%d)", len(args), len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM products`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	sortCol := "created_at"
	switch f.Sort {
	case "name":
		sortCol = "name"
	case "basePrice":
		sortCol = "base_price"
	case "updatedAt":
		sortCol = "updated_at"
	}
	q := `SELECT ` + prodCols + ` FROM products` + clause +
		fmt.Sprintf(" ORDER BY %s %s", sortCol, orderDir(f.Order, false)) + page(f.Limit, f.Offset)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Product, 0)
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *p)
	}
	return items, total, rows.Err()
}

func (r *productRepo) CountByCategory(ctx context.Context, categoryID string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE category_id=$1`, categoryID).Scan(&n)
	return n, err
}

func (r *productRepo) StatusCounts(ctx context.Context) (domain.StatusCounts, error) {
	var sc domain.StatusCounts
	rows, err := r.pool.Query(ctx, `SELECT status, count(*) FROM products GROUP BY status`)
	if err != nil {
		return sc, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return sc, err
		}
		switch status {
		case domain.ProductDraft:
			sc.Draft = n
		case domain.ProductPublished:
			sc.Published = n
		case domain.ProductArchived:
			sc.Archived = n
		}
	}
	sc.Total = sc.Draft + sc.Published + sc.Archived
	return sc, rows.Err()
}

// ---------- carts ----------

type cartRepo struct{ pool *pgxpool.Pool }

func (r *cartRepo) Get(ctx context.Context, userID string) (*domain.Cart, error) {
	var c domain.Cart
	var items []byte
	err := r.pool.QueryRow(ctx,
		`SELECT user_id, items, updated_at FROM carts WHERE user_id=$1`, userID).
		Scan(&c.UserID, &items, &c.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	c.Items = []domain.CartItem{}
	if len(items) > 0 {
		_ = json.Unmarshal(items, &c.Items)
	}
	return &c, nil
}

func (r *cartRepo) Save(ctx context.Context, c *domain.Cart) error {
	items, _ := json.Marshal(c.Items)
	_, err := r.pool.Exec(ctx,
		`INSERT INTO carts (user_id, items, updated_at) VALUES ($1,$2::jsonb,$3)
		 ON CONFLICT (user_id) DO UPDATE SET items=EXCLUDED.items, updated_at=EXCLUDED.updated_at`,
		c.UserID, string(items), c.UpdatedAt)
	return err
}

func (r *cartRepo) Delete(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM carts WHERE user_id=$1`, userID)
	return err
}

// ---------- wishlists ----------

type wishlistRepo struct{ pool *pgxpool.Pool }

func (r *wishlistRepo) Get(ctx context.Context, userID string) (*domain.Wishlist, error) {
	var w domain.Wishlist
	var ids []byte
	err := r.pool.QueryRow(ctx,
		`SELECT user_id, product_ids, updated_at FROM wishlists WHERE user_id=$1`, userID).
		Scan(&w.UserID, &ids, &w.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	w.ProductIDs = []string{}
	if len(ids) > 0 {
		_ = json.Unmarshal(ids, &w.ProductIDs)
	}
	return &w, nil
}

func (r *wishlistRepo) Save(ctx context.Context, w *domain.Wishlist) error {
	ids, _ := json.Marshal(w.ProductIDs)
	_, err := r.pool.Exec(ctx,
		`INSERT INTO wishlists (user_id, product_ids, updated_at) VALUES ($1,$2::jsonb,$3)
		 ON CONFLICT (user_id) DO UPDATE SET product_ids=EXCLUDED.product_ids, updated_at=EXCLUDED.updated_at`,
		w.UserID, string(ids), w.UpdatedAt)
	return err
}

func (r *wishlistRepo) Delete(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM wishlists WHERE user_id=$1`, userID)
	return err
}

// ---------- orders ----------

type orderRepo struct{ pool *pgxpool.Pool }

const orderCols = `id, order_number, user_id, items, address, status, subtotal, discount, coupon_code, shipping_cost, total, payment_method, shipment, payment, currency, created_at, updated_at`

func scanOrder(row pgx.Row) (*domain.Order, error) {
	var o domain.Order
	var items, address, shipment, payment []byte
	if err := row.Scan(&o.ID, &o.OrderNumber, &o.UserID, &items, &address, &o.Status,
		&o.Subtotal, &o.Discount, &o.CouponCode, &o.ShippingCost, &o.Total, &o.PaymentMethod, &shipment, &payment, &o.Currency, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	o.Items = []domain.OrderItem{}
	if len(items) > 0 {
		_ = json.Unmarshal(items, &o.Items)
	}
	if len(address) > 0 {
		_ = json.Unmarshal(address, &o.Address)
	}
	if len(shipment) > 0 {
		_ = json.Unmarshal(shipment, &o.Shipment)
	}
	if len(payment) > 0 {
		_ = json.Unmarshal(payment, &o.Payment)
	}
	return &o, nil
}

func (r *orderRepo) Create(ctx context.Context, o *domain.Order) error {
	items, _ := json.Marshal(o.Items)
	address, _ := json.Marshal(o.Address)
	shipment, _ := json.Marshal(o.Shipment)
	payment, _ := json.Marshal(o.Payment)
	_, err := r.pool.Exec(ctx,
		`INSERT INTO orders (`+orderCols+`)
		 VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb,$15,$16,$17)`,
		o.ID, o.OrderNumber, o.UserID, string(items), string(address), o.Status,
		o.Subtotal, o.Discount, o.CouponCode, o.ShippingCost, o.Total, o.PaymentMethod, string(shipment), string(payment), o.Currency, o.CreatedAt, o.UpdatedAt)
	return err
}

func (r *orderRepo) GetByID(ctx context.Context, id string) (*domain.Order, error) {
	return scanOrder(r.pool.QueryRow(ctx, `SELECT `+orderCols+` FROM orders WHERE id=$1`, id))
}

func (r *orderRepo) Update(ctx context.Context, o *domain.Order) error {
	items, _ := json.Marshal(o.Items)
	address, _ := json.Marshal(o.Address)
	shipment, _ := json.Marshal(o.Shipment)
	payment, _ := json.Marshal(o.Payment)
	tag, err := r.pool.Exec(ctx,
		`UPDATE orders SET order_number=$2, items=$3::jsonb, address=$4::jsonb, status=$5,
		 subtotal=$6, discount=$7, coupon_code=$8, shipping_cost=$9, total=$10, payment_method=$11, shipment=$12::jsonb, payment=$13::jsonb, currency=$14, updated_at=$15 WHERE id=$1`,
		o.ID, o.OrderNumber, string(items), string(address), o.Status,
		o.Subtotal, o.Discount, o.CouponCode, o.ShippingCost, o.Total, o.PaymentMethod, string(shipment), string(payment), o.Currency, o.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *orderRepo) List(ctx context.Context, f domain.OrderFilter) ([]domain.Order, int, error) {
	var where []string
	var args []any
	if f.UserID != "" {
		args = append(args, f.UserID)
		where = append(where, fmt.Sprintf("user_id=$%d", len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM orders`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := `SELECT ` + orderCols + ` FROM orders` + clause + ` ORDER BY created_at DESC` + page(f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Order, 0)
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *o)
	}
	return items, total, rows.Err()
}

// ---------- coupons ----------

type couponRepo struct{ pool *pgxpool.Pool }

const couponCols = `id, code, type, value, min_spend, max_discount, usage_limit, used_count, active, starts_at, ends_at, created_at, updated_at`

func scanCoupon(row pgx.Row) (*domain.Coupon, error) {
	var c domain.Coupon
	if err := row.Scan(&c.ID, &c.Code, &c.Type, &c.Value, &c.MinSpend, &c.MaxDiscount, &c.UsageLimit,
		&c.UsedCount, &c.Active, &c.StartsAt, &c.EndsAt, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *couponRepo) Create(ctx context.Context, c *domain.Coupon) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO coupons (`+couponCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		c.ID, c.Code, c.Type, c.Value, c.MinSpend, c.MaxDiscount, c.UsageLimit, c.UsedCount, c.Active, c.StartsAt, c.EndsAt, c.CreatedAt, c.UpdatedAt)
	return err
}

func (r *couponRepo) Update(ctx context.Context, c *domain.Coupon) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE coupons SET code=$2, type=$3, value=$4, min_spend=$5, max_discount=$6, usage_limit=$7,
		 used_count=$8, active=$9, starts_at=$10, ends_at=$11, updated_at=$12 WHERE id=$1`,
		c.ID, c.Code, c.Type, c.Value, c.MinSpend, c.MaxDiscount, c.UsageLimit, c.UsedCount, c.Active, c.StartsAt, c.EndsAt, c.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *couponRepo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM coupons WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *couponRepo) GetByID(ctx context.Context, id string) (*domain.Coupon, error) {
	return scanCoupon(r.pool.QueryRow(ctx, `SELECT `+couponCols+` FROM coupons WHERE id=$1`, id))
}

func (r *couponRepo) GetByCode(ctx context.Context, code string) (*domain.Coupon, error) {
	return scanCoupon(r.pool.QueryRow(ctx, `SELECT `+couponCols+` FROM coupons WHERE code=$1`, code))
}

func (r *couponRepo) List(ctx context.Context, f domain.CouponFilter) ([]domain.Coupon, int, error) {
	var where []string
	var args []any
	if f.Active != nil {
		args = append(args, *f.Active)
		where = append(where, fmt.Sprintf("active=$%d", len(args)))
	}
	if f.Search != "" {
		args = append(args, like(strings.ToUpper(f.Search)))
		where = append(where, fmt.Sprintf("code ILIKE $%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM coupons`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + couponCols + ` FROM coupons` + clause + ` ORDER BY created_at DESC` + page(f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Coupon, 0)
	for rows.Next() {
		c, err := scanCoupon(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *c)
	}
	return items, total, rows.Err()
}

// ---------- reviews ----------

type reviewRepo struct{ pool *pgxpool.Pool }

const reviewCols = `id, product_id, user_id, author_name, rating, comment, status, created_at, updated_at`

func scanReview(row pgx.Row) (*domain.Review, error) {
	var r domain.Review
	if err := row.Scan(&r.ID, &r.ProductID, &r.UserID, &r.AuthorName, &r.Rating, &r.Comment, &r.Status, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &r, nil
}

func (r *reviewRepo) Create(ctx context.Context, rv *domain.Review) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO reviews (`+reviewCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		rv.ID, rv.ProductID, rv.UserID, rv.AuthorName, rv.Rating, rv.Comment, rv.Status, rv.CreatedAt, rv.UpdatedAt)
	return err
}

func (r *reviewRepo) Update(ctx context.Context, rv *domain.Review) error {
	tag, err := r.pool.Exec(ctx, `UPDATE reviews SET rating=$2, comment=$3, status=$4, updated_at=$5 WHERE id=$1`,
		rv.ID, rv.Rating, rv.Comment, rv.Status, rv.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *reviewRepo) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM reviews WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *reviewRepo) GetByID(ctx context.Context, id string) (*domain.Review, error) {
	return scanReview(r.pool.QueryRow(ctx, `SELECT `+reviewCols+` FROM reviews WHERE id=$1`, id))
}

func (r *reviewRepo) List(ctx context.Context, f domain.ReviewFilter) ([]domain.Review, int, error) {
	var where []string
	var args []any
	if f.ProductID != "" {
		args = append(args, f.ProductID)
		where = append(where, fmt.Sprintf("product_id=$%d", len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM reviews`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + reviewCols + ` FROM reviews` + clause + ` ORDER BY created_at DESC` + page(f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Review, 0)
	for rows.Next() {
		rv, err := scanReview(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *rv)
	}
	return items, total, rows.Err()
}

// ---------- inquiries ----------

type inquiryRepo struct{ pool *pgxpool.Pool }

const inqCols = `id, name, email, phone, product_id, message, status, created_at, updated_at`

func scanInquiry(row pgx.Row) (*domain.Inquiry, error) {
	var i domain.Inquiry
	if err := row.Scan(&i.ID, &i.Name, &i.Email, &i.Phone, &i.ProductID, &i.Message, &i.Status, &i.CreatedAt, &i.UpdatedAt); err != nil {
		return nil, mapErr(err)
	}
	return &i, nil
}

func (r *inquiryRepo) Create(ctx context.Context, i *domain.Inquiry) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO inquiries (`+inqCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		i.ID, i.Name, i.Email, i.Phone, i.ProductID, i.Message, i.Status, i.CreatedAt, i.UpdatedAt)
	return err
}

func (r *inquiryRepo) Update(ctx context.Context, i *domain.Inquiry) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE inquiries SET name=$2, email=$3, phone=$4, product_id=$5, message=$6, status=$7, updated_at=$8 WHERE id=$1`,
		i.ID, i.Name, i.Email, i.Phone, i.ProductID, i.Message, i.Status, i.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *inquiryRepo) GetByID(ctx context.Context, id string) (*domain.Inquiry, error) {
	return scanInquiry(r.pool.QueryRow(ctx, `SELECT `+inqCols+` FROM inquiries WHERE id=$1`, id))
}

func (r *inquiryRepo) List(ctx context.Context, f domain.InquiryFilter) ([]domain.Inquiry, int, error) {
	var where []string
	var args []any
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status=$%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM inquiries`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Default newest-first (desc) unless order=asc — mirrors the Mongo store.
	q := `SELECT ` + inqCols + ` FROM inquiries` + clause +
		fmt.Sprintf(" ORDER BY created_at %s", orderDir(f.Order, true)) + page(f.Limit, f.Offset)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.Inquiry, 0)
	for rows.Next() {
		i, err := scanInquiry(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *i)
	}
	return items, total, rows.Err()
}

func (r *inquiryRepo) CountByStatus(ctx context.Context, status string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM inquiries WHERE status=$1`, status).Scan(&n)
	return n, err
}

// ---------- settings ----------

type settingRepo struct{ pool *pgxpool.Pool }

func (r *settingRepo) Get(ctx context.Context) (*domain.Setting, error) {
	var s domain.Setting
	var socials []byte
	err := r.pool.QueryRow(ctx,
		`SELECT id, company_name, tagline, email, phone, whatsapp, address, logo_url, socials, updated_at
		 FROM settings ORDER BY updated_at DESC LIMIT 1`).
		Scan(&s.ID, &s.CompanyName, &s.Tagline, &s.Email, &s.Phone, &s.WhatsApp, &s.Address, &s.LogoURL, &socials, &s.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	if len(socials) > 0 {
		_ = json.Unmarshal(socials, &s.Socials)
	}
	return &s, nil
}

func (r *settingRepo) Upsert(ctx context.Context, s *domain.Setting) error {
	socials, _ := json.Marshal(s.Socials)
	_, err := r.pool.Exec(ctx,
		`INSERT INTO settings (id, company_name, tagline, email, phone, whatsapp, address, logo_url, socials, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10)
		 ON CONFLICT (id) DO UPDATE SET
		   company_name=EXCLUDED.company_name, tagline=EXCLUDED.tagline, email=EXCLUDED.email,
		   phone=EXCLUDED.phone, whatsapp=EXCLUDED.whatsapp, address=EXCLUDED.address,
		   logo_url=EXCLUDED.logo_url, socials=EXCLUDED.socials, updated_at=EXCLUDED.updated_at`,
		s.ID, s.CompanyName, s.Tagline, s.Email, s.Phone, s.WhatsApp, s.Address, s.LogoURL, string(socials), s.UpdatedAt)
	return err
}

// ---------- audit logs ----------

type auditRepo struct{ pool *pgxpool.Pool }

const auditCols = `id, actor_id, actor_email, action, entity, entity_id, summary, created_at`

func (r *auditRepo) Create(ctx context.Context, l *domain.AuditLog) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO audit_logs (`+auditCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		l.ID, l.ActorID, l.ActorEmail, l.Action, l.Entity, l.EntityID, l.Summary, l.CreatedAt)
	return err
}

func (r *auditRepo) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	var where []string
	var args []any
	if f.Action != "" {
		args = append(args, f.Action)
		where = append(where, fmt.Sprintf("action=$%d", len(args)))
	}
	if f.Entity != "" {
		args = append(args, f.Entity)
		where = append(where, fmt.Sprintf("entity=$%d", len(args)))
	}
	if f.ActorID != "" {
		args = append(args, f.ActorID)
		where = append(where, fmt.Sprintf("actor_id=$%d", len(args)))
	}
	if f.From != nil {
		args = append(args, *f.From)
		where = append(where, fmt.Sprintf("created_at>=$%d", len(args)))
	}
	if f.To != nil {
		args = append(args, *f.To)
		where = append(where, fmt.Sprintf("created_at<$%d", len(args)))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := `SELECT ` + auditCols + ` FROM audit_logs` + clause + ` ORDER BY created_at DESC` + page(f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]domain.AuditLog, 0)
	for rows.Next() {
		var l domain.AuditLog
		if err := rows.Scan(&l.ID, &l.ActorID, &l.ActorEmail, &l.Action, &l.Entity, &l.EntityID, &l.Summary, &l.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, l)
	}
	return items, total, rows.Err()
}
