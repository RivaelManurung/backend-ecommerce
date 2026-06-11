package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"e-katalog/backend/internal/config"
)

func testConfig() config.Config {
	return config.Config{
		Port:              "0",
		GinMode:           "test",
		CORSAllowOrigins:  []string{"http://localhost:3000"},
		JWTSecret:         "test-secret",
		TokenTTL:          time.Hour,
		StoreDriver:       "memory",
		MongoDB:           "ekatalog",
		SeedAdminName:     "Catalog Admin",
		SeedAdminEmail:    "admin@ekatalog.test",
		SeedAdminPassword: "admin12345",
		SeedSuperEmail:    "superadmin@ekatalog.test",
		SeedSuperPassword: "super12345",
	}
}

type apiResp struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	app, err := New(context.Background(), testConfig())
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return app
}

func do(t *testing.T, app *App, method, path, token string, body any) (*httptest.ResponseRecorder, apiResp) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)
	var parsed apiResp
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return rec, parsed
}

func login(t *testing.T, app *App, email, password string) string {
	t.Helper()
	rec, resp := do(t, app, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": email, "password": password,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: status %d body %s", email, rec.Code, rec.Body.String())
	}
	var data struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(resp.Data, &data)
	if data.Token == "" {
		t.Fatal("login returned empty token")
	}
	return data.Token
}

func TestAuthFlow(t *testing.T) {
	app := newTestApp(t)

	// Bad credentials → 401.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "admin@ekatalog.test", "password": "wrongpassword",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad creds: want 401 got %d", rec.Code)
	}

	// Protected route without token → 401.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/admin/categories", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: want 401 got %d", rec.Code)
	}

	token := login(t, app, "admin@ekatalog.test", "admin12345")
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/auth/me", token, nil); rec.Code != http.StatusOK {
		t.Fatalf("me: want 200 got %d", rec.Code)
	}
}

func TestRBACSettings(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	superToken := login(t, app, "superadmin@ekatalog.test", "super12345")

	body := map[string]any{"companyName": "Updated Co"}
	if rec, _ := do(t, app, http.MethodPut, "/api/v1/admin/settings", adminToken, body); rec.Code != http.StatusForbidden {
		t.Fatalf("admin settings PUT: want 403 got %d", rec.Code)
	}
	if rec, _ := do(t, app, http.MethodPut, "/api/v1/admin/settings", superToken, body); rec.Code != http.StatusOK {
		t.Fatalf("super settings PUT: want 200 got %d", rec.Code)
	}
}

func TestCatalogLifecycle(t *testing.T) {
	app := newTestApp(t)
	token := login(t, app, "admin@ekatalog.test", "admin12345")

	// Create category.
	rec, resp := do(t, app, http.MethodPost, "/api/v1/admin/categories", token, map[string]any{
		"name": "Gadgets", "status": "active", "sortOrder": 1,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create category: want 201 got %d body %s", rec.Code, rec.Body.String())
	}
	var cat struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal(resp.Data, &cat)
	if cat.ID == "" || cat.Slug != "gadgets" {
		t.Fatalf("unexpected category: %+v", cat)
	}

	// Create product (draft).
	rec, resp = do(t, app, http.MethodPost, "/api/v1/admin/products", token, map[string]any{
		"name": "Wireless Mouse", "categoryId": cat.ID, "basePrice": 250000, "status": "draft",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create product: want 201 got %d body %s", rec.Code, rec.Body.String())
	}
	var prod struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal(resp.Data, &prod)

	// Draft must NOT appear in public listing.
	_, pub := do(t, app, http.MethodGet, "/api/v1/public/products?search=Wireless", "", nil)
	var beforeList []map[string]any
	_ = json.Unmarshal(pub.Data, &beforeList)
	if len(beforeList) != 0 {
		t.Fatalf("draft product leaked to public: %d", len(beforeList))
	}

	// Invalid status transition draft→archived must fail (422).
	if rec, _ := do(t, app, http.MethodPut, "/api/v1/admin/products/"+prod.ID, token, map[string]any{
		"name": "Wireless Mouse", "categoryId": cat.ID, "basePrice": 250000, "status": "archived",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid transition: want 422 got %d", rec.Code)
	}

	// Publish.
	if rec, _ := do(t, app, http.MethodPut, "/api/v1/admin/products/"+prod.ID, token, map[string]any{
		"name": "Wireless Mouse", "categoryId": cat.ID, "basePrice": 250000, "status": "published",
	}); rec.Code != http.StatusOK {
		t.Fatalf("publish: want 200 got %d", rec.Code)
	}

	// Now visible publicly by slug.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/public/products/"+prod.Slug, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("public detail: want 200 got %d", rec.Code)
	}

	// Deleting a category with products → 409.
	if rec, _ := do(t, app, http.MethodDelete, "/api/v1/admin/categories/"+cat.ID, token, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete category with products: want 409 got %d", rec.Code)
	}

	// Public inquiry submission.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/public/inquiries", "", map[string]any{
		"name": "Jane", "email": "jane@example.com", "message": "Is this in stock?",
	}); rec.Code != http.StatusCreated {
		t.Fatalf("inquiry: want 201 got %d", rec.Code)
	}

	// Audit log should have recorded mutations.
	_, audit := do(t, app, http.MethodGet, "/api/v1/admin/audit-logs", token, nil)
	var logs []map[string]any
	_ = json.Unmarshal(audit.Data, &logs)
	if len(logs) == 0 {
		t.Fatal("expected audit log entries")
	}
}
