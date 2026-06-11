# E-Katalog Backend

Production-grade catalog API built with **Go + Gin**, clean layered architecture
(handler → service → repository), and a swappable storage layer (in-memory or
MongoDB).

## Run

```bash
go mod tidy            # first time only
cp .env.example .env   # optional — sensible defaults are built in
go run ./cmd/api
```

Server listens on `http://localhost:8080`. With no `MONGODB_URI` set it uses the
**in-memory store** (seeded with demo data), so it runs with zero external
dependencies. Set `MONGODB_URI` to use MongoDB.

## Validate

```bash
go fmt ./...
go vet ./...
go test ./...
go build ./...
```

## Architecture

```
cmd/api                 # entrypoint
internal/
  config/               # env config (+ .env loader)
  server/               # router assembly + dependency wiring (+ integration tests)
  middleware/           # recovery, CORS, auth (bearer), RBAC
  domain/               # entities + repository interfaces (no framework imports)
  store/{memory,mongo}/ # two Store implementations + shared Seed()
  module/<x>/           # auth, category, product, inquiry, setting, auditlog, dashboard, publicapi
  pkg/                  # response, apperror, pagination, security, slugger, validate, id
```

## API

Base path `/api/v1`. Standard envelope:
`{"success":true,"data":...,"meta":...}` / `{"success":false,"error":{code,message,details}}`.

See [`../docs/workflow/02-backend-contract.md`](../docs/workflow/02-backend-contract.md)
for the full endpoint list, payloads, RBAC matrix, and validation rules.

Seed accounts (created on first boot):
- Admin — `admin@ekatalog.test` / `admin12345`
- Super Admin — `superadmin@ekatalog.test` / `super12345`
# backend-ecommerce
