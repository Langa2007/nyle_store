package config

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestLoadFromDefaultsToNeonAndUsesPortDefault(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL_NEON":  "postgres://neon.example/db",
		"DATABASE_URL_LOCAL": "jdbc:postgresql://localhost:5432/local_db",
	}

	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	parsed, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("DatabaseURL is invalid: %v", err)
	}
	if cfg.DatabaseTarget != "neon" || parsed.Host != "neon.example" || parsed.Query().Get("sslmode") != "require" {
		t.Errorf("unexpected default target/URL: target=%q host=%q sslmode=%q", cfg.DatabaseTarget, parsed.Host, parsed.Query().Get("sslmode"))
	}
	if got := parsed.Query().Get("search_path"); got != "public" {
		t.Errorf("database search_path = %q, want public", got)
	}
	pgxConfig, err := pgx.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("pgx rejected configured database URL: %v", err)
	}
	if got := pgxConfig.RuntimeParams["search_path"]; got != "public" {
		t.Errorf("pgx search_path = %q, want public", got)
	}
	if cfg.Port != "5000" {
		t.Errorf("Port = %q, want 5000", cfg.Port)
	}
}

func TestLoadFromSelectsLocalDatabaseAndBuildsCredentials(t *testing.T) {
	values := map[string]string{
		"DATABASE_TARGET":             "local",
		"DATABASE_URL_LOCAL":          "jdbc:postgresql://localhost:5432/nyle_store",
		"DATABASE_URL_LOCAL_USERNAME": "local-user",
		"DATABASE_URL_LOCAL_PASSWORD": "local-pass",
		"DATABASE_URL_NEON":           "postgres://neon.example/db",
		"PUBLIC_API_RATE_LIMIT_MAX":   "250",
	}
	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	parsed, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("DatabaseURL is invalid: %v", err)
	}
	username := parsed.User.Username()
	password, _ := parsed.User.Password()
	if cfg.DatabaseTarget != "local" || parsed.Scheme != "postgresql" || username != "local-user" || password != "local-pass" {
		t.Errorf("local connection target or credentials not applied")
	}
	if got := parsed.Query().Get("sslmode"); got != "disable" {
		t.Errorf("local sslmode = %q, want disable", got)
	}
	if cfg.PublicAPIRateLimitMax != 250 {
		t.Errorf("public rate limit = %d, want 250", cfg.PublicAPIRateLimitMax)
	}
}

func TestLoadFromSupportsExplicitNeonSelectionAndSSLOverride(t *testing.T) {
	values := map[string]string{
		"DATABASE_TARGET":    "neon",
		"DATABASE_URL_NEON":  "postgres://neon.example/db?sslmode=disable",
		"DATABASE_URL_LOCAL": "postgres://localhost/db",
		"DATABASE_SSLMODE":   "verify-full",
	}
	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	parsed, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("DatabaseURL is invalid: %v", err)
	}
	if cfg.DatabaseTarget != "neon" || parsed.Query().Get("sslmode") != "verify-full" {
		t.Errorf("Neon target/SSL override not applied")
	}
}

func TestLoadFromLoadsAuthConfigurationAndVendorDurations(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL_NEON":           "postgres://neon.example/db",
		"JWT_SECRET":                  "access-secret",
		"JWT_REFRESH_SECRET":          "refresh-secret",
		"JWT_EXPIRES":                 "90m",
		"GOOGLE_CLIENT_ID":            "google-client-id",
		"RESEND_API_KEY":              "resend-key",
		"RESEND_FROM_EMAIL":           "Store <auth@example.test>",
		"ADMIN_EMAIL":                 "ops@example.test, admin@example.test",
		"FRONTEND_URL":                "https://store.example",
		"SELLER_FRONTEND_URL":         "https://seller.example.test",
		"VERIF_DURATION_HOURS":        "48",
		"MAGIC_LINK_DURATION_MINUTES": "30",
		"LOGIN_OTP_DURATION_MINUTES":  "12",
	}

	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	if cfg.JWTSecret != "access-secret" || cfg.JWTRefreshSecret != "refresh-secret" ||
		cfg.JWTExpires != "90m" || cfg.ResendAPIKey != "resend-key" ||
		cfg.GoogleClientID != "google-client-id" ||
		cfg.ResendFromEmail != "Store <auth@example.test>" ||
		cfg.AdminEmail != "ops@example.test, admin@example.test" || cfg.FrontendURL != "https://store.example" ||
		cfg.SellerFrontendURL != "https://seller.example.test" {
		t.Errorf("auth configuration values were not loaded")
	}
	if cfg.VendorVerificationTTL != 48*time.Hour ||
		cfg.VendorMagicLinkTTL != 30*time.Minute ||
		cfg.VendorLoginOTPTTL != 12*time.Minute {
		t.Errorf("vendor TTLs = %s/%s/%s, want 48h/30m/12m",
			cfg.VendorVerificationTTL, cfg.VendorMagicLinkTTL, cfg.VendorLoginOTPTTL)
	}
}

func TestLoadFromLoadsMediaProviderCredentials(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL_NEON":     "postgres://neon.example/db",
		"CLOUDINARY_CLOUD_NAME": "nyle-test",
		"CLOUDINARY_API_KEY":    "test-key",
		"CLOUDINARY_API_SECRET": "test-secret",
		"RESEND_API_KEY":        "test-resend-key",
		"RESEND_FROM_EMAIL":     "Nyle Test <test@example.test>",
	}
	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	if cfg.CloudinaryCloudName != "nyle-test" || cfg.CloudinaryAPIKey != "test-key" || cfg.CloudinaryAPISecret != "test-secret" {
		t.Fatalf("Cloudinary configuration was not loaded")
	}
	if cfg.ResendAPIKey != "test-resend-key" || cfg.ResendFromEmail != "Nyle Test <test@example.test>" {
		t.Fatalf("Resend configuration was not loaded")
	}
}

func TestLoadFromRejectsInvalidVendorDurations(t *testing.T) {
	for _, invalid := range []string{"0", "-1", "one"} {
		values := map[string]string{
			"DATABASE_URL":               "postgres://localhost/nyle",
			"LOGIN_OTP_DURATION_MINUTES": invalid,
		}
		if _, err := LoadFrom(func(key string) string { return values[key] }); err == nil {
			t.Errorf("LoadFrom() with LOGIN_OTP_DURATION_MINUTES=%q succeeded", invalid)
		}
	}
}

func TestLoadFromRequiresDatabaseURL(t *testing.T) {
	_, err := LoadFrom(func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "database URL") {
		t.Fatalf("LoadFrom() error = %v, want database URL validation error", err)
	}
}

func TestLoadFromLeavesRedisDisabledWhenNotConfigured(t *testing.T) {
	cfg, err := LoadFrom(func(key string) string {
		if key == "DATABASE_URL" {
			return "postgres://localhost/nyle"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	if cfg.RedisURL != "" {
		t.Fatalf("RedisURL = %q, want disabled when REDIS_URL is unset", cfg.RedisURL)
	}
}

func TestLoadFromRejectsInvalidPort(t *testing.T) {
	_, err := LoadFrom(func(key string) string {
		if key == "DATABASE_URL" {
			return "postgres://localhost/nyle"
		}
		if key == "PORT" {
			return "70000"
		}
		return ""
	})
	if err == nil || !strings.Contains(err.Error(), "PORT") {
		t.Fatalf("LoadFrom() error = %v, want PORT validation error", err)
	}
}

func TestLoadFromRejectsUnknownDatabaseTargetAndInvalidRateLimit(t *testing.T) {
	for _, values := range []map[string]string{
		{"DATABASE_TARGET": "remote", "DATABASE_URL_NEON": "postgres://neon.example/db"},
		{"DATABASE_URL": "postgres://localhost/db", "PUBLIC_API_RATE_LIMIT_MAX": "0"},
	} {
		if _, err := LoadFrom(func(key string) string { return values[key] }); err == nil {
			t.Errorf("LoadFrom(%v) succeeded, want validation error", values)
		}
	}
}

func TestParseEnvLineIgnoresMalformedEntriesWithoutEchoingTheirValue(t *testing.T) {
	if _, _, valid := parseEnvLine(`nyle-frontend\.env`); valid {
		t.Fatal("expected malformed environment line to be ignored")
	}

	key, value, valid := parseEnvLine(`FRONTEND_URL=https://store.example # local comment`)
	if !valid {
		t.Fatal("expected valid environment assignment")
	}
	if key != "FRONTEND_URL" || value != "https://store.example" {
		t.Errorf("parsed assignment = %q=%q", key, value)
	}
}
