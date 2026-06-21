# E-Katalog backend — common dev tasks.
# Usage: `make <target>` (run `make` or `make help` to list).

# Pull DATABASE_URL / PORT out of .env for the db + run targets (no extra config).
DATABASE_URL ?= $(shell grep -E '^DATABASE_URL=' .env 2>/dev/null | cut -d= -f2-)
PORT ?= $(shell grep -E '^PORT=' .env 2>/dev/null | cut -d= -f2- || echo 8080)
PORT := $(if $(strip $(PORT)),$(strip $(PORT)),8080)

.DEFAULT_GOAL := help
.PHONY: help dev run build test test-race cover fmt vet tidy reseed fresh psql clean stop restart

help: ## List available targets
	@echo "E-Katalog backend tasks:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| sort | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

dev: ## Run the API in dev mode (reads .env; migrates + seeds on boot)
	go run ./cmd/api/main.go

stop: ## Stop whatever is listening on the API port
	@PID=$$(lsof -ti tcp:$(PORT) 2>/dev/null || ss -ltnp 2>/dev/null | grep ":$(PORT) " | grep -oP 'pid=\K[0-9]+' | head -1); \
	if [ -n "$$PID" ]; then kill $$PID && echo "stopped pid $$PID on :$(PORT)"; sleep 1; else echo "nothing listening on :$(PORT)"; fi

restart: stop dev ## Stop the running server, then start fresh

build: ## Compile the API binary to ./bin/api
	@mkdir -p bin
	go build -o bin/api ./cmd/api
	@echo "built ./bin/api"

run: build ## Build then run the compiled binary
	./bin/api

test: ## Run all tests
	go test ./...

test-race: ## Run tests with the race detector
	go test -race ./...

cover: ## Run tests with a coverage summary
	go test -cover ./...

fmt: ## Format all Go files
	gofmt -w ./internal/... ./cmd/...

vet: ## Run go vet
	go vet ./...

tidy: ## Tidy go.mod / go.sum
	go mod tidy

reseed: ## DESTRUCTIVE: wipe the local dev DB so the next boot reseeds fresh
	@if [ -z "$(DATABASE_URL)" ]; then echo "DATABASE_URL not found in .env (STORE_DRIVER=memory needs no reseed)"; exit 1; fi
	@echo "Wiping schema in the local dev database..."
	@psql "$(DATABASE_URL)" -c "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"
	@echo "Done. Run 'make dev' to migrate + load the full seed."

fresh: stop reseed dev ## Stop server, wipe the dev DB, then start with the full seed

psql: ## Open a psql shell to the local dev database
	@psql "$(DATABASE_URL)"

clean: ## Remove build artifacts
	rm -rf bin
