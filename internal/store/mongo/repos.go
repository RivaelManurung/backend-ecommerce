package mongo

import (
	"context"
	"errors"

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
	return findList[domain.AuditLog](ctx, r.c, filter, sortDoc("createdAt", true), f.Offset, f.Limit)
}
