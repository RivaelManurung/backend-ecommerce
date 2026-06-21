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
	"e-katalog/backend/internal/module/payment"
)

func testConfig() config.Config {
	return config.Config{
		Port:                 "0",
		GinMode:              "test",
		CORSAllowOrigins:     []string{"http://localhost:3000"},
		JWTSecret:            "test-secret",
		TokenTTL:             time.Hour,
		AuthRateLimit:        20,
		AuthRateWindow:       time.Minute,
		ShippingOrigin:       "DKI Jakarta",
		PaymentWebhookSecret: "test-webhook-secret",
		StoreDriver:          "memory",
		MongoDB:              "ekatalog",
		SeedAdminName:        "Catalog Admin",
		SeedAdminEmail:       "admin@ekatalog.test",
		SeedAdminPassword:    "admin12345",
		SeedSuperEmail:       "superadmin@ekatalog.test",
		SeedSuperPassword:    "super12345",
		SeedDemo:             false,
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
	return newTestAppWithConfig(t, testConfig())
}

func newTestAppWithConfig(t *testing.T, cfg config.Config) *App {
	t.Helper()
	app, err := New(context.Background(), cfg)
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

// postRaw sends a raw JSON body with an X-Signature header (for webhook tests).
func postRaw(t *testing.T, app *App, path string, body []byte, signature string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", signature)
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)
	return rec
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

func TestCustomerRegister(t *testing.T) {
	app := newTestApp(t)

	// Successful registration → 201 with a token and a customer-role user.
	rec, resp := do(t, app, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"name": "Rina Shopper", "email": "Rina@Example.com", "password": "secret123",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: want 201 got %d body %s", rec.Code, rec.Body.String())
	}
	var data struct {
		Token string `json:"token"`
		User  struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		} `json:"user"`
	}
	_ = json.Unmarshal(resp.Data, &data)
	if data.Token == "" {
		t.Fatal("register returned empty token")
	}
	if data.User.Role != "customer" {
		t.Fatalf("register role: want customer got %q", data.User.Role)
	}
	if data.User.Email != "rina@example.com" {
		t.Fatalf("email not normalised: got %q", data.User.Email)
	}

	// The new customer can authenticate (case-insensitive email).
	_ = login(t, app, "rina@example.com", "secret123")

	// Duplicate email (any case) → 409.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"name": "Someone Else", "email": "RINA@example.com", "password": "another1",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate register: want 409 got %d", rec.Code)
	}

	// Short password fails validation → 422.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"name": "Tiny Pass", "email": "tiny@example.com", "password": "123",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short password: want 422 got %d", rec.Code)
	}
}

func TestAuthRateLimit(t *testing.T) {
	cfg := testConfig()
	cfg.AuthRateLimit = 3
	cfg.AuthRateWindow = time.Minute
	app := newTestAppWithConfig(t, cfg)

	// The first 3 attempts pass the limiter (401 for bad creds is fine — it
	// means the request reached the handler). The 4th must be throttled (429).
	for i := 0; i < 3; i++ {
		rec, _ := do(t, app, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"email": "admin@ekatalog.test", "password": "wrongpassword",
		})
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d throttled too early", i+1)
		}
	}
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "admin@ekatalog.test", "password": "wrongpassword",
	}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th attempt: want 429 got %d", rec.Code)
	}
}

// publishProduct creates a category + published product with one variant and
// returns the product ID, variant ID, and variant stock.
func publishProduct(t *testing.T, app *App, adminToken string, stock int) (string, string) {
	t.Helper()
	_, catResp := do(t, app, http.MethodPost, "/api/v1/admin/categories", adminToken, map[string]any{
		"name": "CartCat", "status": "active", "sortOrder": 1,
	})
	var cat struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(catResp.Data, &cat)

	_, prodResp := do(t, app, http.MethodPost, "/api/v1/admin/products", adminToken, map[string]any{
		"name": "Cart Test Product", "categoryId": cat.ID, "basePrice": 50000, "status": "published",
	})
	var prod struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(prodResp.Data, &prod)

	_, varResp := do(t, app, http.MethodPost, "/api/v1/admin/products/"+prod.ID+"/variants", adminToken, map[string]any{
		"name": "Default", "sku": "CART-1", "price": 50000, "stock": stock,
	})
	// The variant endpoint returns the updated product; pull the last variant.
	var withVar struct {
		Variants []struct {
			ID string `json:"id"`
		} `json:"variants"`
	}
	_ = json.Unmarshal(varResp.Data, &withVar)
	if len(withVar.Variants) == 0 {
		t.Fatalf("no variant created: %s", varResp.Data)
	}
	return prod.ID, withVar.Variants[len(withVar.Variants)-1].ID
}

func registerCustomer(t *testing.T, app *App, email string) string {
	t.Helper()
	rec, resp := do(t, app, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"name": "Cart Shopper", "email": email, "password": "secret123",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %s: status %d body %s", email, rec.Code, rec.Body.String())
	}
	var data struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(resp.Data, &data)
	return data.Token
}

type cartView struct {
	Items []struct {
		VariantID string `json:"variantId"`
		Quantity  int    `json:"quantity"`
		LineTotal int    `json:"lineTotal"`
		Available bool   `json:"available"`
	} `json:"items"`
	Subtotal int `json:"subtotal"`
	Count    int `json:"count"`
}

func TestCartFlow(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	prodID, variantID := publishProduct(t, app, adminToken, 5)
	custToken := registerCustomer(t, app, "cart1@test.com")

	// Empty cart for a fresh customer.
	rec, resp := do(t, app, http.MethodGet, "/api/v1/cart", custToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get cart: want 200 got %d", rec.Code)
	}
	var view cartView
	_ = json.Unmarshal(resp.Data, &view)
	if len(view.Items) != 0 || view.Count != 0 {
		t.Fatalf("new cart should be empty: %+v", view)
	}

	// Add 2 → subtotal 100000, count 2.
	_, resp = do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 2,
	})
	_ = json.Unmarshal(resp.Data, &view)
	if view.Count != 2 || view.Subtotal != 100000 {
		t.Fatalf("after add: want count=2 subtotal=100000 got %+v", view)
	}

	// Adding again increments (2+2=4).
	_, resp = do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 2,
	})
	_ = json.Unmarshal(resp.Data, &view)
	if view.Count != 4 {
		t.Fatalf("after re-add: want count=4 got %d", view.Count)
	}

	// Update beyond stock (10) is capped to stock (5).
	_, resp = do(t, app, http.MethodPatch, "/api/v1/cart/items/"+variantID, custToken, map[string]any{"quantity": 10})
	_ = json.Unmarshal(resp.Data, &view)
	if view.Count != 5 {
		t.Fatalf("stock cap: want count=5 got %d", view.Count)
	}

	// Update to 0 removes the line.
	_, resp = do(t, app, http.MethodPatch, "/api/v1/cart/items/"+variantID, custToken, map[string]any{"quantity": 0})
	_ = json.Unmarshal(resp.Data, &view)
	if len(view.Items) != 0 {
		t.Fatalf("update to 0 should remove line: %+v", view)
	}

	// Unauthenticated cart access → 401.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/cart", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon cart: want 401 got %d", rec.Code)
	}
}

func TestCartMerge(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	prodID, variantID := publishProduct(t, app, adminToken, 20)
	custToken := registerCustomer(t, app, "merge@test.com")

	// Seed the server cart with 1.
	do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 1,
	})

	// Merge a guest cart of 3 (same variant) + 1 unknown item (skipped).
	_, resp := do(t, app, http.MethodPost, "/api/v1/cart/merge", custToken, map[string]any{
		"items": []map[string]any{
			{"productId": prodID, "variantId": variantID, "quantity": 3},
			{"productId": "deadbeef", "variantId": "deadbeef", "quantity": 9},
		},
	})
	var view cartView
	_ = json.Unmarshal(resp.Data, &view)
	if view.Count != 4 || len(view.Items) != 1 {
		t.Fatalf("merge: want count=4, 1 line got %+v", view)
	}
}

func TestWishlistFlow(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	prodID, _ := publishProduct(t, app, adminToken, 5)
	custToken := registerCustomer(t, app, "wish1@test.com")

	type wlResp struct {
		Items []struct {
			ID        string `json:"id"`
			Available bool   `json:"available"`
		} `json:"items"`
	}

	// Empty initially.
	_, resp := do(t, app, http.MethodGet, "/api/v1/wishlist", custToken, nil)
	var wl wlResp
	_ = json.Unmarshal(resp.Data, &wl)
	if len(wl.Items) != 0 {
		t.Fatalf("new wishlist should be empty: %+v", wl)
	}

	// Add product.
	_, resp = do(t, app, http.MethodPost, "/api/v1/wishlist/items", custToken, map[string]any{"productId": prodID})
	_ = json.Unmarshal(resp.Data, &wl)
	if len(wl.Items) != 1 || wl.Items[0].ID != prodID {
		t.Fatalf("after add: want 1 item got %+v", wl)
	}

	// Adding again is a no-op (still 1).
	_, resp = do(t, app, http.MethodPost, "/api/v1/wishlist/items", custToken, map[string]any{"productId": prodID})
	_ = json.Unmarshal(resp.Data, &wl)
	if len(wl.Items) != 1 {
		t.Fatalf("re-add should be idempotent: %+v", wl)
	}

	// Remove.
	_, resp = do(t, app, http.MethodDelete, "/api/v1/wishlist/items/"+prodID, custToken, nil)
	_ = json.Unmarshal(resp.Data, &wl)
	if len(wl.Items) != 0 {
		t.Fatalf("after remove: want empty got %+v", wl)
	}

	// Merge (valid + bogus → only valid kept).
	_, resp = do(t, app, http.MethodPost, "/api/v1/wishlist/merge", custToken, map[string]any{
		"productIds": []string{prodID, "deadbeef"},
	})
	_ = json.Unmarshal(resp.Data, &wl)
	if len(wl.Items) != 1 || wl.Items[0].ID != prodID {
		t.Fatalf("merge: want 1 valid item got %+v", wl)
	}

	// Anonymous → 401.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/wishlist", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon wishlist: want 401 got %d", rec.Code)
	}
}

type orderResp struct {
	ID           string `json:"id"`
	OrderNumber  string `json:"orderNumber"`
	Status       string `json:"status"`
	Subtotal     int    `json:"subtotal"`
	ShippingCost int    `json:"shippingCost"`
	Total        int    `json:"total"`
	Items        []struct {
		VariantID string `json:"variantId"`
		Quantity  int    `json:"quantity"`
		LineTotal int    `json:"lineTotal"`
	} `json:"items"`
	Payment struct {
		Status string `json:"status"`
	} `json:"payment"`
	Shipment struct {
		Courier        string `json:"courier"`
		TrackingNumber string `json:"trackingNumber"`
	} `json:"shipment"`
}

func validAddress() map[string]any {
	return map[string]any{
		"fullName": "Sari Dewi", "phone": "081200001234",
		"address": "Jl. Mawar No. 1", "province": "DKI Jakarta", "city": "Jakarta", "postalCode": "12345",
	}
}

func checkoutBody() map[string]any {
	return map[string]any{
		"address": validAddress(), "courier": "JNE", "service": "REG", "paymentMethod": "bank",
	}
}

func TestCheckoutFlow(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	prodID, variantID := publishProduct(t, app, adminToken, 5) // stock 5, price 50000
	custToken := registerCustomer(t, app, "checkout@test.com")

	// Empty cart → checkout 409 (with a valid courier so binding passes first).
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/orders", custToken, checkoutBody()); rec.Code != http.StatusConflict {
		t.Fatalf("empty checkout: want 409 got %d", rec.Code)
	}

	// Add 3 to cart.
	do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 3,
	})

	// Missing courier/address fields → 422.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/orders", custToken, map[string]any{
		"address": map[string]any{"fullName": "X"},
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad address: want 422 got %d", rec.Code)
	}

	// Shipping quote reflects the cart weight (3 × default 500g = 1.5kg → 2kg).
	_, quoteResp := do(t, app, http.MethodPost, "/api/v1/shipping/quote", custToken, map[string]any{"province": "DKI Jakarta"})
	var quote struct {
		Options []struct {
			Courier string `json:"courier"`
			Cost    int    `json:"cost"`
		} `json:"options"`
		Weight int `json:"weight"`
	}
	_ = json.Unmarshal(quoteResp.Data, &quote)
	if quote.Weight != 1500 || len(quote.Options) == 0 {
		t.Fatalf("shipping quote: want weight=1500 with options, got %+v", quote)
	}

	// Checkout → 201, pending, subtotal 150000 + ongkir (JNE zone1 10000×2kg=20000).
	rec, resp := do(t, app, http.MethodPost, "/api/v1/orders", custToken, checkoutBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: want 201 got %d body %s", rec.Code, rec.Body.String())
	}
	var order orderResp
	_ = json.Unmarshal(resp.Data, &order)
	if order.Status != "pending" || order.Subtotal != 150000 || order.ShippingCost != 20000 || order.Total != 170000 {
		t.Fatalf("unexpected order totals: %+v", order)
	}
	if order.Payment.Status != "unpaid" {
		t.Fatalf("new order should be unpaid, got %q", order.Payment.Status)
	}
	if order.OrderNumber == "" {
		t.Fatal("order number not generated")
	}

	// Cart is cleared after checkout.
	_, cartResp := do(t, app, http.MethodGet, "/api/v1/cart", custToken, nil)
	var cv cartView
	_ = json.Unmarshal(cartResp.Data, &cv)
	if cv.Count != 0 {
		t.Fatalf("cart should be empty after checkout, got count=%d", cv.Count)
	}

	// Stock decremented 5→2: adding 3 ok, but a second checkout of 3 must fail.
	do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 3,
	})
	// The cart add itself caps at remaining stock (2), so checkout succeeds with 2.
	_, c2 := do(t, app, http.MethodGet, "/api/v1/cart", custToken, nil)
	_ = json.Unmarshal(c2.Data, &cv)
	if cv.Count != 2 {
		t.Fatalf("expected cart capped to remaining stock 2, got %d", cv.Count)
	}

	// Order appears in history.
	_, listResp := do(t, app, http.MethodGet, "/api/v1/orders", custToken, nil)
	var history []orderResp
	_ = json.Unmarshal(listResp.Data, &history)
	if len(history) != 1 {
		t.Fatalf("history: want 1 order got %d", len(history))
	}

	// Another customer cannot read this order (404, not 403, to avoid leaking).
	otherToken := registerCustomer(t, app, "other@test.com")
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/orders/"+order.ID, otherToken, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user order read: want 404 got %d", rec.Code)
	}
	// Owner can read it.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/orders/"+order.ID, custToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("owner order read: want 200 got %d", rec.Code)
	}

	// Admin: list orders + valid status transition pending→paid.
	_, adminList := do(t, app, http.MethodGet, "/api/v1/admin/orders", adminToken, nil)
	var allOrders []orderResp
	_ = json.Unmarshal(adminList.Data, &allOrders)
	if len(allOrders) == 0 {
		t.Fatal("admin should see orders")
	}
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/orders/"+order.ID+"/status", adminToken, map[string]any{"status": "paid"}); rec.Code != http.StatusOK {
		t.Fatalf("status pending→paid: want 200 got %d", rec.Code)
	}
	// Invalid transition paid→delivered → 422.
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/orders/"+order.ID+"/status", adminToken, map[string]any{"status": "delivered"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid transition: want 422 got %d", rec.Code)
	}
	// Customer cannot hit admin order routes → 403.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/admin/orders", custToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("customer admin orders: want 403 got %d", rec.Code)
	}
}

func TestPaymentWebhookAndTracking(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	prodID, variantID := publishProduct(t, app, adminToken, 10)
	custToken := registerCustomer(t, app, "pay@test.com")
	do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 1,
	})
	_, resp := do(t, app, http.MethodPost, "/api/v1/orders", custToken, checkoutBody())
	var order orderResp
	_ = json.Unmarshal(resp.Data, &order)

	// Webhook with a bad signature → 401, order stays unpaid.
	body := []byte(`{"reference":"` + order.ID + `","status":"paid"}`)
	if rec := postRaw(t, app, "/api/v1/payments/webhook", body, "deadbeef"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad sig webhook: want 401 got %d", rec.Code)
	}

	// Correctly-signed webhook → 200, order becomes paid.
	sig := payment.Sign("test-webhook-secret", body)
	if rec := postRaw(t, app, "/api/v1/payments/webhook", body, sig); rec.Code != http.StatusOK {
		t.Fatalf("signed webhook: want 200 got %d body %s", rec.Code, rec.Body.String())
	}
	_, oResp := do(t, app, http.MethodGet, "/api/v1/orders/"+order.ID, custToken, nil)
	var paid orderResp
	_ = json.Unmarshal(oResp.Data, &paid)
	if paid.Status != "paid" || paid.Payment.Status != "paid" {
		t.Fatalf("after webhook: want status/payment=paid got %+v", paid)
	}

	// Admin sets AWB → order auto-advances to shipped.
	_, shipResp := do(t, app, http.MethodPatch, "/api/v1/admin/orders/"+order.ID+"/shipment", adminToken, map[string]any{
		"courier": "JNE", "service": "REG", "trackingNumber": "JNE0099887766",
	})
	var shipped orderResp
	_ = json.Unmarshal(shipResp.Data, &shipped)
	if shipped.Status != "shipped" || shipped.Shipment.TrackingNumber != "JNE0099887766" {
		t.Fatalf("after shipment: want shipped+AWB got %+v", shipped)
	}

	// Tracking timeline reflects the shipped state.
	_, trackResp := do(t, app, http.MethodGet, "/api/v1/orders/"+order.ID+"/tracking", custToken, nil)
	var track struct {
		Status         string `json:"status"`
		TrackingNumber string `json:"trackingNumber"`
		Events         []struct {
			Status string `json:"status"`
			Done   bool   `json:"done"`
		} `json:"events"`
	}
	_ = json.Unmarshal(trackResp.Data, &track)
	if track.Status != "shipped" || track.TrackingNumber != "JNE0099887766" {
		t.Fatalf("tracking: want shipped+AWB got %+v", track)
	}
	doneCount := 0
	for _, e := range track.Events {
		if e.Done {
			doneCount++
		}
	}
	if doneCount != 4 { // pending, paid, processing, shipped
		t.Fatalf("tracking done steps: want 4 got %d", doneCount)
	}
}

func TestCustomerManagement(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	superToken := login(t, app, "superadmin@ekatalog.test", "super12345")
	prodID, variantID := publishProduct(t, app, adminToken, 5)

	// Register two customers; one places + pays for an order.
	custToken := registerCustomer(t, app, "buyer@test.com")
	lurkerToken := registerCustomer(t, app, "lurker@test.com")
	do(t, app, http.MethodPost, "/api/v1/cart/items", custToken, map[string]any{
		"productId": prodID, "variantId": variantID, "quantity": 2,
	})
	_, oResp := do(t, app, http.MethodPost, "/api/v1/orders", custToken, checkoutBody())
	var order orderResp
	_ = json.Unmarshal(oResp.Data, &order)
	body := []byte(`{"reference":"` + order.ID + `","status":"paid"}`)
	postRaw(t, app, "/api/v1/payments/webhook", body, payment.Sign("test-webhook-secret", body))

	// List customers (admin allowed) — exactly the 2 registered, no admin accounts.
	_, listResp := do(t, app, http.MethodGet, "/api/v1/admin/customers", adminToken, nil)
	var customers []struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	_ = json.Unmarshal(listResp.Data, &customers)
	if len(customers) != 2 {
		t.Fatalf("customers: want 2 got %d", len(customers))
	}
	for _, c := range customers {
		if c.Role != "customer" {
			t.Fatalf("non-customer leaked into list: %s", c.Role)
		}
	}

	// Search filter.
	_, searchResp := do(t, app, http.MethodGet, "/api/v1/admin/customers?search=buyer", adminToken, nil)
	var found []struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(searchResp.Data, &found)
	if len(found) != 1 {
		t.Fatalf("search buyer: want 1 got %d", len(found))
	}
	buyerID := found[0].ID

	// 360 profile: stats reflect the paid order, order history + activity present.
	_, profResp := do(t, app, http.MethodGet, "/api/v1/admin/customers/"+buyerID, adminToken, nil)
	var profile struct {
		User  struct{ Active bool } `json:"user"`
		Stats struct {
			OrderCount int `json:"orderCount"`
			PaidOrders int `json:"paidOrders"`
			TotalSpent int `json:"totalSpent"`
		} `json:"stats"`
		Orders   []map[string]any `json:"orders"`
		Activity []map[string]any `json:"activity"`
	}
	_ = json.Unmarshal(profResp.Data, &profile)
	if profile.Stats.OrderCount != 1 || profile.Stats.PaidOrders != 1 || profile.Stats.TotalSpent != order.Total {
		t.Fatalf("unexpected stats: %+v (order total %d)", profile.Stats, order.Total)
	}
	if len(profile.Orders) != 1 || len(profile.Activity) == 0 {
		t.Fatalf("profile missing orders/activity: %d/%d", len(profile.Orders), len(profile.Activity))
	}

	// Block requires super_admin: admin → 403.
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/customers/"+buyerID+"/status", adminToken, map[string]any{"active": false}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin block: want 403 got %d", rec.Code)
	}
	// Super admin blocks the customer.
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/customers/"+buyerID+"/status", superToken, map[string]any{"active": false}); rec.Code != http.StatusOK {
		t.Fatalf("super block: want 200 got %d", rec.Code)
	}
	// Blocked customer can no longer authenticate.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/cart", custToken, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("blocked customer cart: want 401 got %d", rec.Code)
	}
	// An active customer cannot access the customer-management API → 403.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/admin/customers", lurkerToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("customer hits admin customers: want 403 got %d", rec.Code)
	}
}

func TestAdminUsers(t *testing.T) {
	app := newTestApp(t)
	adminToken := login(t, app, "admin@ekatalog.test", "admin12345")
	superToken := login(t, app, "superadmin@ekatalog.test", "super12345")

	// Admin-user management is super_admin only.
	if rec, _ := do(t, app, http.MethodGet, "/api/v1/admin/admin-users", adminToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("admin lists admin-users: want 403 got %d", rec.Code)
	}

	// Super lists the two seeded staff accounts.
	_, listResp := do(t, app, http.MethodGet, "/api/v1/admin/admin-users", superToken, nil)
	var staff []struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	_ = json.Unmarshal(listResp.Data, &staff)
	if len(staff) != 2 {
		t.Fatalf("staff list: want 2 got %d", len(staff))
	}
	var superID string
	for _, u := range staff {
		if u.Email == "superadmin@ekatalog.test" {
			superID = u.ID
		}
	}

	// Create a new admin.
	rec, createResp := do(t, app, http.MethodPost, "/api/v1/admin/admin-users", superToken, map[string]any{
		"name": "New Staff", "email": "staff@ekatalog.test", "password": "staff12345", "role": "admin",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin: want 201 got %d body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createResp.Data, &created)

	// New admin can authenticate.
	_ = login(t, app, "staff@ekatalog.test", "staff12345")

	// Duplicate email → 409.
	if rec, _ := do(t, app, http.MethodPost, "/api/v1/admin/admin-users", superToken, map[string]any{
		"name": "Dupe", "email": "staff@ekatalog.test", "password": "another123", "role": "admin",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate admin: want 409 got %d", rec.Code)
	}

	// Promote the new admin to super_admin.
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/admin-users/"+created.ID, superToken, map[string]any{
		"name": "New Staff", "role": "super_admin",
	}); rec.Code != http.StatusOK {
		t.Fatalf("promote admin: want 200 got %d", rec.Code)
	}

	// Self-lockout guards: can't change own role or deactivate self.
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/admin-users/"+superID, superToken, map[string]any{
		"name": "Super Admin", "role": "admin",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("self role change: want 400 got %d", rec.Code)
	}
	no := false
	if rec, _ := do(t, app, http.MethodPatch, "/api/v1/admin/admin-users/"+superID, superToken, map[string]any{
		"name": "Super Admin", "role": "super_admin", "active": no,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("self deactivate: want 400 got %d", rec.Code)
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
