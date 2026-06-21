package mongo

import (
	"context"
	"errors"
	"strings"

	"e-katalog/backend/internal/domain"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// mapErr converts driver "no documents" into the domain sentinel.
func mapErr(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return domain.ErrNotFound
	}
	return err
}

func findList[T any](ctx context.Context, coll *mongo.Collection, filter bson.M, sort bson.D, skip, limit int) ([]T, int, error) {
	total, err := coll.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	opts := options.Find().SetSort(sort).SetSkip(int64(skip))
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	items := make([]T, 0)
	if err := cur.All(ctx, &items); err != nil {
		return nil, 0, err
	}
	return items, int(total), nil
}

// ---------- users ----------

type userRepo struct{ c *mongo.Collection }

func (r *userRepo) Create(ctx context.Context, u *domain.User) error {
	_, err := r.c.InsertOne(ctx, u)
	return err
}

func (r *userRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	var u domain.User
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&u); err != nil {
		return nil, mapErr(err)
	}
	return &u, nil
}

func (r *userRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	var u domain.User
	if err := r.c.FindOne(ctx, bson.M{"email": email}).Decode(&u); err != nil {
		return nil, mapErr(err)
	}
	return &u, nil
}

func (r *userRepo) Update(ctx context.Context, u *domain.User) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": u.ID}, u)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *userRepo) List(ctx context.Context, f domain.UserListFilter) ([]domain.User, int, error) {
	filter := bson.M{}
	if f.Role != "" {
		filter["role"] = f.Role
	}
	if len(f.Roles) > 0 {
		filter["role"] = bson.M{"$in": f.Roles}
	}
	if f.Active != nil {
		filter["active"] = *f.Active
	}
	if f.Search != "" {
		filter["$or"] = []bson.M{
			{"name": searchRegex(f.Search)},
			{"email": searchRegex(f.Search)},
		}
	}
	return findList[domain.User](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}

// ---------- carts ----------

type cartRepo struct{ c *mongo.Collection }

func (r *cartRepo) Get(ctx context.Context, userID string) (*domain.Cart, error) {
	var cart domain.Cart
	if err := r.c.FindOne(ctx, bson.M{"_id": userID}).Decode(&cart); err != nil {
		return nil, mapErr(err)
	}
	if cart.Items == nil {
		cart.Items = []domain.CartItem{}
	}
	return &cart, nil
}

func (r *cartRepo) Save(ctx context.Context, cart *domain.Cart) error {
	_, err := r.c.ReplaceOne(ctx, bson.M{"_id": cart.UserID}, cart,
		options.Replace().SetUpsert(true))
	return err
}

func (r *cartRepo) Delete(ctx context.Context, userID string) error {
	_, err := r.c.DeleteOne(ctx, bson.M{"_id": userID})
	return err
}

// ---------- wishlists ----------

type wishlistRepo struct{ c *mongo.Collection }

func (r *wishlistRepo) Get(ctx context.Context, userID string) (*domain.Wishlist, error) {
	var w domain.Wishlist
	if err := r.c.FindOne(ctx, bson.M{"_id": userID}).Decode(&w); err != nil {
		return nil, mapErr(err)
	}
	if w.ProductIDs == nil {
		w.ProductIDs = []string{}
	}
	return &w, nil
}

func (r *wishlistRepo) Save(ctx context.Context, w *domain.Wishlist) error {
	_, err := r.c.ReplaceOne(ctx, bson.M{"_id": w.UserID}, w, options.Replace().SetUpsert(true))
	return err
}

func (r *wishlistRepo) Delete(ctx context.Context, userID string) error {
	_, err := r.c.DeleteOne(ctx, bson.M{"_id": userID})
	return err
}

// ---------- orders ----------

type orderRepo struct{ c *mongo.Collection }

func (r *orderRepo) Create(ctx context.Context, o *domain.Order) error {
	_, err := r.c.InsertOne(ctx, o)
	return err
}

func (r *orderRepo) GetByID(ctx context.Context, id string) (*domain.Order, error) {
	var o domain.Order
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&o); err != nil {
		return nil, mapErr(err)
	}
	return &o, nil
}

func (r *orderRepo) Update(ctx context.Context, o *domain.Order) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": o.ID}, o)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *orderRepo) List(ctx context.Context, f domain.OrderFilter) ([]domain.Order, int, error) {
	filter := bson.M{}
	if f.UserID != "" {
		filter["userId"] = f.UserID
	}
	if f.Status != "" {
		filter["status"] = f.Status
	}
	return findList[domain.Order](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}

// ---------- coupons ----------

type couponRepo struct{ c *mongo.Collection }

func (r *couponRepo) Create(ctx context.Context, c *domain.Coupon) error {
	_, err := r.c.InsertOne(ctx, c)
	return err
}

func (r *couponRepo) Update(ctx context.Context, c *domain.Coupon) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": c.ID}, c)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *couponRepo) Delete(ctx context.Context, id string) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *couponRepo) GetByID(ctx context.Context, id string) (*domain.Coupon, error) {
	var c domain.Coupon
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&c); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *couponRepo) GetByCode(ctx context.Context, code string) (*domain.Coupon, error) {
	var c domain.Coupon
	if err := r.c.FindOne(ctx, bson.M{"code": code}).Decode(&c); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *couponRepo) List(ctx context.Context, f domain.CouponFilter) ([]domain.Coupon, int, error) {
	filter := bson.M{}
	if f.Active != nil {
		filter["active"] = *f.Active
	}
	if f.Search != "" {
		filter["code"] = searchRegex(strings.ToUpper(f.Search))
	}
	return findList[domain.Coupon](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}

// ---------- reviews ----------

type reviewRepo struct{ c *mongo.Collection }

func (r *reviewRepo) Create(ctx context.Context, rv *domain.Review) error {
	_, err := r.c.InsertOne(ctx, rv)
	return err
}

func (r *reviewRepo) Update(ctx context.Context, rv *domain.Review) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": rv.ID}, rv)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *reviewRepo) Delete(ctx context.Context, id string) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *reviewRepo) GetByID(ctx context.Context, id string) (*domain.Review, error) {
	var rv domain.Review
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&rv); err != nil {
		return nil, mapErr(err)
	}
	return &rv, nil
}

func (r *reviewRepo) List(ctx context.Context, f domain.ReviewFilter) ([]domain.Review, int, error) {
	filter := bson.M{}
	if f.ProductID != "" {
		filter["productId"] = f.ProductID
	}
	if f.Status != "" {
		filter["status"] = f.Status
	}
	return findList[domain.Review](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}

// ---------- categories ----------

type categoryRepo struct{ c *mongo.Collection }

func (r *categoryRepo) Create(ctx context.Context, c *domain.Category) error {
	_, err := r.c.InsertOne(ctx, c)
	return err
}

func (r *categoryRepo) Update(ctx context.Context, c *domain.Category) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": c.ID}, c)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *categoryRepo) Delete(ctx context.Context, id string) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *categoryRepo) GetByID(ctx context.Context, id string) (*domain.Category, error) {
	var c domain.Category
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&c); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *categoryRepo) GetBySlug(ctx context.Context, slug string) (*domain.Category, error) {
	var c domain.Category
	if err := r.c.FindOne(ctx, bson.M{"slug": slug}).Decode(&c); err != nil {
		return nil, mapErr(err)
	}
	return &c, nil
}

func (r *categoryRepo) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	filter := bson.M{"slug": slug}
	if excludeID != "" {
		filter["_id"] = bson.M{"$ne": excludeID}
	}
	n, err := r.c.CountDocuments(ctx, filter)
	return n > 0, err
}

func (r *categoryRepo) List(ctx context.Context, f domain.CategoryFilter) ([]domain.Category, int, error) {
	filter := bson.M{}
	if f.Status != "" {
		filter["status"] = f.Status
	}
	if f.Search != "" {
		filter["name"] = searchRegex(f.Search)
	}
	sortField := "createdAt"
	switch f.Sort {
	case "name", "sortOrder":
		sortField = f.Sort
	}
	return findList[domain.Category](ctx, r.c, filter, sortDoc(sortField, f.Order == "desc"), f.Offset, f.Limit)
}

func (r *categoryRepo) Count(ctx context.Context) (int, error) {
	n, err := r.c.CountDocuments(ctx, bson.M{})
	return int(n), err
}

// ---------- products ----------

type productRepo struct{ c *mongo.Collection }

func (r *productRepo) Create(ctx context.Context, p *domain.Product) error {
	_, err := r.c.InsertOne(ctx, p)
	return err
}

func (r *productRepo) Update(ctx context.Context, p *domain.Product) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": p.ID}, p)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *productRepo) Delete(ctx context.Context, id string) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *productRepo) GetByID(ctx context.Context, id string) (*domain.Product, error) {
	var p domain.Product
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&p); err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

func (r *productRepo) GetBySlug(ctx context.Context, slug string) (*domain.Product, error) {
	var p domain.Product
	if err := r.c.FindOne(ctx, bson.M{"slug": slug}).Decode(&p); err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

func (r *productRepo) SlugExists(ctx context.Context, slug, excludeID string) (bool, error) {
	filter := bson.M{"slug": slug}
	if excludeID != "" {
		filter["_id"] = bson.M{"$ne": excludeID}
	}
	n, err := r.c.CountDocuments(ctx, filter)
	return n > 0, err
}

func (r *productRepo) List(ctx context.Context, f domain.ProductFilter) ([]domain.Product, int, error) {
	filter := bson.M{}
	if f.OnlyPublished {
		filter["status"] = domain.ProductPublished
	} else if f.Status != "" {
		filter["status"] = f.Status
	}
	if f.CategoryID != "" {
		filter["categoryId"] = f.CategoryID
	}
	if f.Search != "" {
		filter["$or"] = bson.A{
			bson.M{"name": searchRegex(f.Search)},
			bson.M{"description": searchRegex(f.Search)},
		}
	}
	sortField := "createdAt"
	switch f.Sort {
	case "name", "basePrice", "updatedAt":
		sortField = f.Sort
	}
	return findList[domain.Product](ctx, r.c, filter, sortDoc(sortField, f.Order == "desc"), f.Offset, f.Limit)
}

func (r *productRepo) CountByCategory(ctx context.Context, categoryID string) (int, error) {
	n, err := r.c.CountDocuments(ctx, bson.M{"categoryId": categoryID})
	return int(n), err
}

func (r *productRepo) StatusCounts(ctx context.Context) (domain.StatusCounts, error) {
	var sc domain.StatusCounts
	for status, target := range map[string]*int{
		domain.ProductDraft:     &sc.Draft,
		domain.ProductPublished: &sc.Published,
		domain.ProductArchived:  &sc.Archived,
	} {
		n, err := r.c.CountDocuments(ctx, bson.M{"status": status})
		if err != nil {
			return sc, err
		}
		*target = int(n)
	}
	sc.Total = sc.Draft + sc.Published + sc.Archived
	return sc, nil
}

// ---------- inquiries ----------

type inquiryRepo struct{ c *mongo.Collection }

func (r *inquiryRepo) Create(ctx context.Context, i *domain.Inquiry) error {
	_, err := r.c.InsertOne(ctx, i)
	return err
}

func (r *inquiryRepo) Update(ctx context.Context, i *domain.Inquiry) error {
	res, err := r.c.ReplaceOne(ctx, bson.M{"_id": i.ID}, i)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *inquiryRepo) GetByID(ctx context.Context, id string) (*domain.Inquiry, error) {
	var i domain.Inquiry
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&i); err != nil {
		return nil, mapErr(err)
	}
	return &i, nil
}

func (r *inquiryRepo) List(ctx context.Context, f domain.InquiryFilter) ([]domain.Inquiry, int, error) {
	filter := bson.M{}
	if f.Status != "" {
		filter["status"] = f.Status
	}
	return findList[domain.Inquiry](ctx, r.c, filter, sortDoc("createdAt", f.Order != "asc"), f.Offset, f.Limit)
}

func (r *inquiryRepo) CountByStatus(ctx context.Context, status string) (int, error) {
	n, err := r.c.CountDocuments(ctx, bson.M{"status": status})
	return int(n), err
}

// ---------- settings ----------

type settingRepo struct{ c *mongo.Collection }

func (r *settingRepo) Get(ctx context.Context) (*domain.Setting, error) {
	var s domain.Setting
	if err := r.c.FindOne(ctx, bson.M{}).Decode(&s); err != nil {
		return nil, mapErr(err)
	}
	return &s, nil
}

func (r *settingRepo) Upsert(ctx context.Context, s *domain.Setting) error {
	_, err := r.c.ReplaceOne(ctx, bson.M{"_id": s.ID}, s, options.Replace().SetUpsert(true))
	return err
}

// ---------- audit logs ----------

type auditRepo struct{ c *mongo.Collection }

func (r *auditRepo) Create(ctx context.Context, l *domain.AuditLog) error {
	_, err := r.c.InsertOne(ctx, l)
	return err
}

func (r *auditRepo) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	filter := bson.M{}
	if f.Action != "" {
		filter["action"] = f.Action
	}
	if f.Entity != "" {
		filter["entity"] = f.Entity
	}
	if f.ActorID != "" {
		filter["actorId"] = f.ActorID
	}
	if f.From != nil || f.To != nil {
		rng := bson.M{}
		if f.From != nil {
			rng["$gte"] = *f.From
		}
		if f.To != nil {
			rng["$lt"] = *f.To
		}
		filter["createdAt"] = rng
	}
	return findList[domain.AuditLog](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}
