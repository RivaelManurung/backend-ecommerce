// Package server wires configuration, the storage driver, services, and HTTP
// routes into a ready-to-run application.
package server

import (
	"context"
	"log"
	"net/http"

	"e-katalog/backend/internal/config"
	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/middleware"
	"e-katalog/backend/internal/pkg/googleauth"

	"e-katalog/backend/internal/module/adminuser"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/module/auth"
	"e-katalog/backend/internal/module/cart"
	"e-katalog/backend/internal/module/category"
	"e-katalog/backend/internal/module/coupon"
	"e-katalog/backend/internal/module/customer"
	"e-katalog/backend/internal/module/dashboard"
	"e-katalog/backend/internal/module/inquiry"
	"e-katalog/backend/internal/module/inventory"
	"e-katalog/backend/internal/module/order"
	"e-katalog/backend/internal/module/payment"
	"e-katalog/backend/internal/module/product"
	"e-katalog/backend/internal/module/publicapi"
	"e-katalog/backend/internal/module/reports"
	"e-katalog/backend/internal/module/review"
	"e-katalog/backend/internal/module/setting"
	"e-katalog/backend/internal/module/shipping"
	"e-katalog/backend/internal/module/wishlist"
	"e-katalog/backend/internal/store"
	"e-katalog/backend/internal/store/memory"
	mongostore "e-katalog/backend/internal/store/mongo"
	pgstore "e-katalog/backend/internal/store/postgres"

	"github.com/gin-gonic/gin"
)

// App bundles the HTTP engine and the backing store so callers can run and
// gracefully close it.
type App struct {
	Engine *gin.Engine
	Store  domain.Store
}

// New builds the application: selects the storage driver, seeds it, wires every
// module, and registers routes.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	st, err := buildStore(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := store.Seed(ctx, st, cfg); err != nil {
		return nil, err
	}

	gin.SetMode(ginMode(cfg.GinMode))
	engine := gin.New()
	_ = engine.SetTrustedProxies(nil)
	engine.Use(gin.Logger(), middleware.Recovery(), middleware.CORS(cfg.CORSAllowOrigins))
	engine.NoRoute(middleware.NotFound())

	engine.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"status": "ok", "store": cfg.StoreDriver}})
	})

	// Services.
	auditSvc := auditlog.NewService(st.AuditLogs())
	var googleVerifier *googleauth.Verifier
	if cfg.GoogleClientID != "" {
		googleVerifier = googleauth.NewVerifier(cfg.GoogleClientID, googleauth.GoogleKeyFunc())
	}
	authSvc := auth.NewService(st.Users(), auditSvc, cfg.JWTSecret, cfg.TokenTTL, googleVerifier, auth.LogMailer{}, cfg.AppBaseURL)
	catSvc := category.NewService(st.Categories(), st.Products(), auditSvc)
	prodSvc := product.NewService(st.Products(), st.Categories(), auditSvc)
	cartSvc := cart.NewService(st.Carts(), st.Products())
	wishlistSvc := wishlist.NewService(st.Wishlists(), st.Products())
	shippingSvc := shipping.NewService(cfg.ShippingOrigin)
	orderSvc := order.NewService(st.Orders(), st.Carts(), st.Products(), st.Coupons(), shippingSvc, auditSvc)
	customerSvc := customer.NewService(st, auditSvc)
	adminUserSvc := adminuser.NewService(st.Users(), auditSvc)
	inventorySvc := inventory.NewService(st.Products())
	couponSvc := coupon.NewService(st.Coupons(), auditSvc)
	reviewSvc := review.NewService(st.Reviews(), st.Products(), auditSvc)
	inqSvc := inquiry.NewService(st.Inquiries(), auditSvc)
	setSvc := setting.NewService(st.Settings(), auditSvc)
	dashSvc := dashboard.NewService(st)
	reportsSvc := reports.NewService(st)

	// Handlers.
	authH := auth.NewHandler(authSvc)
	cartH := cart.NewHandler(cartSvc)
	wishlistH := wishlist.NewHandler(wishlistSvc)
	orderH := order.NewHandler(orderSvc)
	customerH := customer.NewHandler(customerSvc)
	adminUserH := adminuser.NewHandler(adminUserSvc)
	inventoryH := inventory.NewHandler(inventorySvc)
	couponH := coupon.NewHandler(couponSvc)
	reviewH := review.NewHandler(reviewSvc)
	shippingH := shipping.NewHandler(shippingSvc, st.Carts(), st.Products())
	paymentH := payment.NewHandler(cfg.PaymentWebhookSecret, orderSvc)
	catH := category.NewHandler(catSvc)
	prodH := product.NewHandler(prodSvc)
	inqH := inquiry.NewHandler(inqSvc)
	setH := setting.NewHandler(setSvc)
	auditH := auditlog.NewHandler(auditSvc)
	dashH := dashboard.NewHandler(dashSvc)
	reportsH := reports.NewHandler(reportsSvc)
	publicH := publicapi.NewHandler(st, prodSvc, inqSvc, setSvc)

	api := engine.Group("/api/v1")

	// Auth. The unauthenticated credential endpoints are rate limited per IP to
	// blunt brute-force and mass sign-up abuse.
	authLimit := middleware.RateLimit(cfg.AuthRateLimit, cfg.AuthRateWindow)
	authGroup := api.Group("/auth")
	authGroup.POST("/login", authLimit, authH.Login)
	authGroup.POST("/register", authLimit, authH.Register)
	authGroup.POST("/google", authLimit, authH.Google)
	authGroup.POST("/forgot-password", authLimit, authH.ForgotPassword)
	authGroup.POST("/reset-password", authLimit, authH.ResetPassword)
	authGroup.POST("/logout", middleware.Auth(cfg.JWTSecret, st.Users()), authH.Logout)
	authGroup.GET("/me", middleware.Auth(cfg.JWTSecret, st.Users()), authH.Me)

	// Account (any authenticated user — customers and admins alike).
	account := api.Group("", middleware.Auth(cfg.JWTSecret, st.Users()))
	cartH.Register(account)
	wishlistH.Register(account)
	orderH.RegisterAccount(account)
	shippingH.Register(account)
	couponH.RegisterAccount(account)
	reviewH.RegisterAccount(account)

	// Admin (authenticated + role-gated).
	admin := api.Group("/admin",
		middleware.Auth(cfg.JWTSecret, st.Users()),
		middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin),
	)
	dashH.Register(admin)
	reportsH.Register(admin)
	catH.Register(admin)
	prodH.Register(admin)
	orderH.RegisterAdmin(admin)
	customerH.Register(admin)
	adminUserH.Register(admin)
	inventoryH.Register(admin)
	couponH.RegisterAdmin(admin)
	reviewH.RegisterAdmin(admin)
	inqH.Register(admin)
	auditH.Register(admin)
	admin.GET("/settings", setH.Get)
	admin.PUT("/settings", middleware.RequireRole(domain.RoleSuperAdmin), setH.Update)

	// Public.
	publicGroup := api.Group("/public")
	publicH.Register(publicGroup)
	reviewH.RegisterPublic(publicGroup)

	// Payment webhook (unauthenticated, HMAC-verified) — gateways post here.
	paymentH.Register(api)

	return &App{Engine: engine, Store: st}, nil
}

func buildStore(ctx context.Context, cfg config.Config) (domain.Store, error) {
	switch cfg.StoreDriver {
	case "mongo":
		log.Printf("store: connecting to MongoDB at %s (db=%s)", cfg.MongoURI, cfg.MongoDB)
		return mongostore.Connect(ctx, cfg)
	case "postgres":
		log.Printf("store: connecting to PostgreSQL")
		return pgstore.Connect(ctx, cfg)
	default:
		log.Printf("store: using in-memory driver (set DATABASE_URL or MONGODB_URI for persistence)")
		return memory.New(), nil
	}
}

func ginMode(mode string) string {
	switch mode {
	case gin.ReleaseMode, gin.DebugMode, gin.TestMode:
		return mode
	default:
		return gin.DebugMode
	}
}
