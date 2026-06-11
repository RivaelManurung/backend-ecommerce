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
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/module/auth"
	"e-katalog/backend/internal/module/category"
	"e-katalog/backend/internal/module/dashboard"
	"e-katalog/backend/internal/module/inquiry"
	"e-katalog/backend/internal/module/product"
	"e-katalog/backend/internal/module/publicapi"
	"e-katalog/backend/internal/module/setting"
	"e-katalog/backend/internal/store"
	"e-katalog/backend/internal/store/memory"
	mongostore "e-katalog/backend/internal/store/mongo"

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
	authSvc := auth.NewService(st.Users(), auditSvc, cfg.JWTSecret, cfg.TokenTTL)
	catSvc := category.NewService(st.Categories(), st.Products(), auditSvc)
	prodSvc := product.NewService(st.Products(), st.Categories(), auditSvc)
	inqSvc := inquiry.NewService(st.Inquiries(), auditSvc)
	setSvc := setting.NewService(st.Settings(), auditSvc)
	dashSvc := dashboard.NewService(st)

	// Handlers.
	authH := auth.NewHandler(authSvc)
	catH := category.NewHandler(catSvc)
	prodH := product.NewHandler(prodSvc)
	inqH := inquiry.NewHandler(inqSvc)
	setH := setting.NewHandler(setSvc)
	auditH := auditlog.NewHandler(auditSvc)
	dashH := dashboard.NewHandler(dashSvc)
	publicH := publicapi.NewHandler(st, prodSvc, inqSvc, setSvc)

	api := engine.Group("/api/v1")

	// Auth.
	authGroup := api.Group("/auth")
	authGroup.POST("/login", authH.Login)
	authGroup.POST("/logout", middleware.Auth(cfg.JWTSecret, st.Users()), authH.Logout)
	authGroup.GET("/me", middleware.Auth(cfg.JWTSecret, st.Users()), authH.Me)

	// Admin (authenticated + role-gated).
	admin := api.Group("/admin",
		middleware.Auth(cfg.JWTSecret, st.Users()),
		middleware.RequireRole(domain.RoleAdmin, domain.RoleSuperAdmin),
	)
	dashH.Register(admin)
	catH.Register(admin)
	prodH.Register(admin)
	inqH.Register(admin)
	auditH.Register(admin)
	admin.GET("/settings", setH.Get)
	admin.PUT("/settings", middleware.RequireRole(domain.RoleSuperAdmin), setH.Update)

	// Public.
	publicH.Register(api.Group("/public"))

	return &App{Engine: engine, Store: st}, nil
}

func buildStore(ctx context.Context, cfg config.Config) (domain.Store, error) {
	if cfg.StoreDriver == "mongo" {
		log.Printf("store: connecting to MongoDB at %s (db=%s)", cfg.MongoURI, cfg.MongoDB)
		return mongostore.Connect(ctx, cfg)
	}
	log.Printf("store: using in-memory driver (set MONGODB_URI to use MongoDB)")
	return memory.New(), nil
}

func ginMode(mode string) string {
	switch mode {
	case gin.ReleaseMode, gin.DebugMode, gin.TestMode:
		return mode
	default:
		return gin.DebugMode
	}
}
