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

	// Storage: "memory" (default) or "mongo". Falls back to memory when
	// MongoURI is empty so the API is fully runnable without a mongod.
	StoreDriver string
	MongoURI    string
	MongoDB     string

	// Seed admin (used by the memory store and by `mongo` first-run seeding).
	SeedAdminName     string
	SeedAdminEmail    string
	SeedAdminPassword string
	SeedSuperEmail    string
	SeedSuperPassword string
}

// Load reads configuration from the environment, loading a local .env file
// first if present (without overriding already-exported variables).
func Load() Config {
	loadDotEnv(".env")

	driver := strings.ToLower(getEnv("STORE_DRIVER", ""))
	mongoURI := getEnv("MONGODB_URI", "")
	if driver == "" {
		if mongoURI != "" {
			driver = "mongo"
		} else {
			driver = "memory"
		}
	}

	return Config{
		Port:             getEnv("PORT", "8080"),
		GinMode:          getEnv("GIN_MODE", "debug"),
		CORSAllowOrigins: splitCSV(getEnv("CORS_ALLOW_ORIGINS", "http://localhost:3000,http://localhost:3001")),

		JWTSecret: getEnv("JWT_SECRET", "dev-insecure-secret-change-me"),
		TokenTTL:  time.Duration(getEnvInt("TOKEN_TTL_HOURS", 24)) * time.Hour,

		StoreDriver: driver,
		MongoURI:    mongoURI,
		MongoDB:     getEnv("MONGODB_DB", "ekatalog"),

		SeedAdminName:     getEnv("SEED_ADMIN_NAME", "Catalog Admin"),
		SeedAdminEmail:    getEnv("SEED_ADMIN_EMAIL", "admin@ekatalog.test"),
		SeedAdminPassword: getEnv("SEED_ADMIN_PASSWORD", "admin12345"),
		SeedSuperEmail:    getEnv("SEED_SUPERADMIN_EMAIL", "superadmin@ekatalog.test"),
		SeedSuperPassword: getEnv("SEED_SUPERADMIN_PASSWORD", "super12345"),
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
