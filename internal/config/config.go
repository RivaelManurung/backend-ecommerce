package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration, loaded from environment variables.
type Config struct {
	Port             string
	GinMode          string
	CORSAllowOrigins []string

	// Auth
	JWTSecret string
	TokenTTL  time.Duration

	// AuthRateLimit / AuthRateWindow throttle the unauthenticated credential
	// endpoints (login, register) per client IP.
	AuthRateLimit  int
	AuthRateWindow time.Duration

	// Shipping origin province (drives the zone-based ongkir calculator).
	ShippingOrigin string

	// PaymentWebhookSecret signs/verifies payment provider webhooks (HMAC-SHA256).
	PaymentWebhookSecret string

	// GoogleClientID enables "Sign in with Google" (empty = feature off).
	GoogleClientID string

	// AppBaseURL is the storefront origin used to build links in emails.
	AppBaseURL string

	// Storage: "memory" (default), "mongo", or "postgres". Auto-detected from
	// MONGODB_URI / DATABASE_URL so the API is runnable without any database.
	StoreDriver string
	MongoURI    string
	MongoDB     string
	PostgresURL string

	// Seed admin (used by the memory store and by `mongo` first-run seeding).
	SeedAdminName     string
	SeedAdminEmail    string
	SeedAdminPassword string
	SeedSuperEmail    string
	SeedSuperPassword string

	// SeedDemo controls whether the rich demo dataset (customers, full catalog,
	// coupons, reviews, orders) is seeded on a fresh database. Core staff + store
	// settings are always seeded regardless. Disable via SEED_DEMO=false.
	SeedDemo bool
}

// Load reads configuration from the environment, loading a local .env file
// first if present (without overriding already-exported variables).
func Load() Config {
	loadDotEnv(".env")

	driver := strings.ToLower(getEnv("STORE_DRIVER", ""))
	mongoURI := getEnv("MONGODB_URI", "")
	postgresURL := getEnv("DATABASE_URL", "")
	if driver == "" {
		switch {
		case mongoURI != "":
			driver = "mongo"
		case postgresURL != "":
			driver = "postgres"
		default:
			driver = "memory"
		}
	}

	return Config{
		Port:             getEnv("PORT", "8080"),
		GinMode:          getEnv("GIN_MODE", "debug"),
		CORSAllowOrigins: splitCSV(getEnv("CORS_ALLOW_ORIGINS", "http://localhost:3000,http://localhost:3001")),

		JWTSecret: getEnv("JWT_SECRET", "dev-insecure-secret-change-me"),
		TokenTTL:  time.Duration(getEnvInt("TOKEN_TTL_HOURS", 24)) * time.Hour,

		AuthRateLimit:  getEnvInt("AUTH_RATE_LIMIT", 10),
		AuthRateWindow: time.Duration(getEnvInt("AUTH_RATE_WINDOW_SECONDS", 60)) * time.Second,

		ShippingOrigin:       getEnv("SHIPPING_ORIGIN_PROVINCE", "DKI Jakarta"),
		PaymentWebhookSecret: getEnv("PAYMENT_WEBHOOK_SECRET", "dev-webhook-secret-change-me"),
		GoogleClientID:       getEnv("GOOGLE_CLIENT_ID", ""),
		AppBaseURL:           getEnv("APP_BASE_URL", "http://localhost:3000"),

		StoreDriver: driver,
		MongoURI:    mongoURI,
		MongoDB:     getEnv("MONGODB_DB", "ekatalog"),
		PostgresURL: postgresURL,

		SeedAdminName:     getEnv("SEED_ADMIN_NAME", "Catalog Admin"),
		SeedAdminEmail:    getEnv("SEED_ADMIN_EMAIL", "admin@ekatalog.test"),
		SeedAdminPassword: getEnv("SEED_ADMIN_PASSWORD", "admin12345"),
		SeedSuperEmail:    getEnv("SEED_SUPERADMIN_EMAIL", "superadmin@ekatalog.test"),
		SeedSuperPassword: getEnv("SEED_SUPERADMIN_PASSWORD", "super12345"),

		SeedDemo: getEnv("SEED_DEMO", "true") != "false",
	}
}

func getEnv(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// loadDotEnv parses a simple KEY=VALUE file and sets variables that are not
// already present in the environment. A missing file is not an error.
func loadDotEnv(path string) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}
