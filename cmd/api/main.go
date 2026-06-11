package main

import (
	"context"
	"log"

	"e-katalog/backend/internal/config"
	"e-katalog/backend/internal/server"
)

func main() {
	cfg := config.Load()

	ctx := context.Background()
	app, err := server.New(ctx, cfg)
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	defer func() { _ = app.Store.Close(context.Background()) }()

	log.Printf("backend listening on :%s", cfg.Port)
	if err := app.Engine.Run(":" + cfg.Port); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}
