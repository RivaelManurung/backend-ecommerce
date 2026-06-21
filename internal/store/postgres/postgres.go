// Package postgres is the PostgreSQL implementation of domain.Store using
// jackc/pgx. It is selected when DATABASE_URL (or STORE_DRIVER=postgres) is set,
// e.g. when running against a Railway Postgres plugin.
package postgres

import (
	"context"
	"time"

	"e-katalog/backend/internal/config"
	"e-katalog/backend/internal/domain"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store implements domain.Store backed by a PostgreSQL connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// Connect dials Postgres, verifies connectivity, ensures the schema exists, and
// returns a ready Store.
func Connect(ctx context.Context, cfg config.Config) (*Store, error) {
	pool, err := pgxpool.New(ctx, cfg.PostgresURL)
	if err != nil {
		return nil, err
	}

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, err
	}

	s := &Store{pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// migrate creates every table if it does not already exist. Idempotent, so it
// is safe to run on each boot.
func (s *Store) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id            TEXT PRIMARY KEY,
			name          TEXT NOT NULL DEFAULT '',
			email         TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL DEFAULT '',
			role          TEXT NOT NULL DEFAULT 'admin',
			active        BOOLEAN NOT NULL DEFAULT TRUE,
			reset_hash    TEXT NOT NULL DEFAULT '',
			reset_expiry  TIMESTAMPTZ,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS reset_hash TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS reset_expiry TIMESTAMPTZ`,
		`CREATE INDEX IF NOT EXISTS idx_users_role ON users (role)`,
		`CREATE TABLE IF NOT EXISTS categories (
			id          TEXT PRIMARY KEY,
			name        TEXT NOT NULL DEFAULT '',
			slug        TEXT NOT NULL UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			status      TEXT NOT NULL DEFAULT 'active',
			sort_order  INTEGER NOT NULL DEFAULT 0,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS products (
			id          TEXT PRIMARY KEY,
			name        TEXT NOT NULL DEFAULT '',
			slug        TEXT NOT NULL UNIQUE,
			category_id TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			status      TEXT NOT NULL DEFAULT 'draft',
			base_price  INTEGER NOT NULL DEFAULT 0,
			currency    TEXT NOT NULL DEFAULT 'IDR',
			images      JSONB NOT NULL DEFAULT '[]',
			variants    JSONB NOT NULL DEFAULT '[]',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_products_category ON products (category_id)`,
		`CREATE INDEX IF NOT EXISTS idx_products_status ON products (status)`,
		`CREATE TABLE IF NOT EXISTS carts (
			user_id    TEXT PRIMARY KEY,
			items      JSONB NOT NULL DEFAULT '[]',
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS wishlists (
			user_id     TEXT PRIMARY KEY,
			product_ids JSONB NOT NULL DEFAULT '[]',
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS orders (
			id             TEXT PRIMARY KEY,
			order_number   TEXT NOT NULL DEFAULT '',
			user_id        TEXT NOT NULL DEFAULT '',
			items          JSONB NOT NULL DEFAULT '[]',
			address        JSONB NOT NULL DEFAULT '{}',
			status         TEXT NOT NULL DEFAULT 'pending',
			subtotal       INTEGER NOT NULL DEFAULT 0,
			shipping_cost  INTEGER NOT NULL DEFAULT 0,
			total          INTEGER NOT NULL DEFAULT 0,
			payment_method TEXT NOT NULL DEFAULT '',
			shipment       JSONB NOT NULL DEFAULT '{}',
			payment        JSONB NOT NULL DEFAULT '{}',
			currency       TEXT NOT NULL DEFAULT 'IDR',
			created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		// Idempotent columns for tables created before shipment/payment existed.
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS shipment JSONB NOT NULL DEFAULT '{}'`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS payment JSONB NOT NULL DEFAULT '{}'`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS discount INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS coupon_code TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_orders_user ON orders (user_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_orders_status ON orders (status)`,
		`CREATE TABLE IF NOT EXISTS reviews (
			id          TEXT PRIMARY KEY,
			product_id  TEXT NOT NULL DEFAULT '',
			user_id     TEXT NOT NULL DEFAULT '',
			author_name TEXT NOT NULL DEFAULT '',
			rating      INTEGER NOT NULL DEFAULT 5,
			comment     TEXT NOT NULL DEFAULT '',
			status      TEXT NOT NULL DEFAULT 'pending',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_reviews_product ON reviews (product_id, status)`,
		`CREATE TABLE IF NOT EXISTS coupons (
			id           TEXT PRIMARY KEY,
			code         TEXT NOT NULL UNIQUE,
			type         TEXT NOT NULL DEFAULT 'percent',
			value        INTEGER NOT NULL DEFAULT 0,
			min_spend    INTEGER NOT NULL DEFAULT 0,
			max_discount INTEGER NOT NULL DEFAULT 0,
			usage_limit  INTEGER NOT NULL DEFAULT 0,
			used_count   INTEGER NOT NULL DEFAULT 0,
			active       BOOLEAN NOT NULL DEFAULT TRUE,
			starts_at    TIMESTAMPTZ,
			ends_at      TIMESTAMPTZ,
			created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS inquiries (
			id         TEXT PRIMARY KEY,
			name       TEXT NOT NULL DEFAULT '',
			email      TEXT NOT NULL DEFAULT '',
			phone      TEXT NOT NULL DEFAULT '',
			product_id TEXT NOT NULL DEFAULT '',
			message    TEXT NOT NULL DEFAULT '',
			status     TEXT NOT NULL DEFAULT 'new',
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			id           TEXT PRIMARY KEY,
			company_name TEXT NOT NULL DEFAULT '',
			tagline      TEXT NOT NULL DEFAULT '',
			email        TEXT NOT NULL DEFAULT '',
			phone        TEXT NOT NULL DEFAULT '',
			whatsapp     TEXT NOT NULL DEFAULT '',
			address      TEXT NOT NULL DEFAULT '',
			logo_url     TEXT NOT NULL DEFAULT '',
			socials      JSONB NOT NULL DEFAULT '{}',
			updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id          TEXT PRIMARY KEY,
			actor_id    TEXT NOT NULL DEFAULT '',
			actor_email TEXT NOT NULL DEFAULT '',
			action      TEXT NOT NULL DEFAULT '',
			entity      TEXT NOT NULL DEFAULT '',
			entity_id   TEXT NOT NULL DEFAULT '',
			summary     TEXT NOT NULL DEFAULT '',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs (created_at DESC)`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Users() domain.UserRepository          { return &userRepo{s.pool} }
func (s *Store) Categories() domain.CategoryRepository { return &categoryRepo{s.pool} }
func (s *Store) Products() domain.ProductRepository    { return &productRepo{s.pool} }
func (s *Store) Carts() domain.CartRepository          { return &cartRepo{s.pool} }
func (s *Store) Wishlists() domain.WishlistRepository  { return &wishlistRepo{s.pool} }
func (s *Store) Orders() domain.OrderRepository        { return &orderRepo{s.pool} }
func (s *Store) Coupons() domain.CouponRepository      { return &couponRepo{s.pool} }
func (s *Store) Reviews() domain.ReviewRepository      { return &reviewRepo{s.pool} }
func (s *Store) Inquiries() domain.InquiryRepository   { return &inquiryRepo{s.pool} }
func (s *Store) Settings() domain.SettingRepository    { return &settingRepo{s.pool} }
func (s *Store) AuditLogs() domain.AuditLogRepository  { return &auditRepo{s.pool} }

func (s *Store) Close(_ context.Context) error {
	s.pool.Close()
	return nil
}

// orderDir returns "ASC" or "DESC". `descDefault` is the direction used when
// the order string is neither "asc" nor "desc".
func orderDir(order string, descDefault bool) string {
	switch order {
	case "asc":
		return "ASC"
	case "desc":
		return "DESC"
	default:
		if descDefault {
			return "DESC"
		}
		return "ASC"
	}
}

// like wraps a search term for a case-insensitive ILIKE substring match.
func like(term string) string { return "%" + term + "%" }
