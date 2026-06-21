// Package mongo is the MongoDB implementation of domain.Store using the
// official go.mongodb.org/mongo-driver/v2. It is used when MONGODB_URI is set.
package mongo

import (
	"context"
	"time"

	"e-katalog/backend/internal/config"
	"e-katalog/backend/internal/domain"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// Store implements domain.Store backed by MongoDB collections.
type Store struct {
	client     *mongo.Client
	db         *mongo.Database
	users      *mongo.Collection
	categories *mongo.Collection
	products   *mongo.Collection
	carts      *mongo.Collection
	wishlists  *mongo.Collection
	orders     *mongo.Collection
	coupons    *mongo.Collection
	reviews    *mongo.Collection
	inquiries  *mongo.Collection
	settings   *mongo.Collection
	auditlogs  *mongo.Collection
}

// Connect dials MongoDB, verifies connectivity, ensures indexes, and returns a
// ready Store.
func Connect(ctx context.Context, cfg config.Config) (*Store, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return nil, err
	}

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}

	db := client.Database(cfg.MongoDB)
	s := &Store{
		client:     client,
		db:         db,
		users:      db.Collection("users"),
		categories: db.Collection("categories"),
		products:   db.Collection("products"),
		carts:      db.Collection("carts"),
		wishlists:  db.Collection("wishlists"),
		orders:     db.Collection("orders"),
		coupons:    db.Collection("coupons"),
		reviews:    db.Collection("reviews"),
		inquiries:  db.Collection("inquiries"),
		settings:   db.Collection("settings"),
		auditlogs:  db.Collection("audit_logs"),
	}
	if err := s.ensureIndexes(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) ensureIndexes(ctx context.Context) error {
	unique := options.Index().SetUnique(true)
	_, err := s.users.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "email", Value: 1}}, Options: unique})
	if err != nil {
		return err
	}
	_, err = s.categories.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "slug", Value: 1}}, Options: unique})
	if err != nil {
		return err
	}
	_, err = s.products.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "slug", Value: 1}}, Options: unique})
	return err
}

func (s *Store) Users() domain.UserRepository          { return &userRepo{s.users} }
func (s *Store) Categories() domain.CategoryRepository { return &categoryRepo{s.categories} }
func (s *Store) Products() domain.ProductRepository    { return &productRepo{s.products} }
func (s *Store) Carts() domain.CartRepository          { return &cartRepo{s.carts} }
func (s *Store) Wishlists() domain.WishlistRepository  { return &wishlistRepo{s.wishlists} }
func (s *Store) Orders() domain.OrderRepository        { return &orderRepo{s.orders} }
func (s *Store) Coupons() domain.CouponRepository      { return &couponRepo{s.coupons} }
func (s *Store) Reviews() domain.ReviewRepository      { return &reviewRepo{s.reviews} }
func (s *Store) Inquiries() domain.InquiryRepository   { return &inquiryRepo{s.inquiries} }
func (s *Store) Settings() domain.SettingRepository    { return &settingRepo{s.settings} }
func (s *Store) AuditLogs() domain.AuditLogRepository  { return &auditRepo{s.auditlogs} }

func (s *Store) Close(ctx context.Context) error { return s.client.Disconnect(ctx) }

// sortDoc builds a Mongo sort document from a field + order.
func sortDoc(field string, desc bool) bson.D {
	dir := 1
	if desc {
		dir = -1
	}
	return bson.D{{Key: field, Value: dir}}
}

func searchRegex(term string) bson.M {
	return bson.M{"$regex": term, "$options": "i"}
}
