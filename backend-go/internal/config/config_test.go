package config

import (
	"strings"
	"testing"
)

func TestLoadFromUsesDatabaseURLPrecedenceAndPortDefault(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL_NEON":  "postgres://neon/db",
		"DATABASE_URL_LOCAL": "postgres://local/db",
		"DATABASE_URL":       "postgres://default/db",
	}

	cfg, err := LoadFrom(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFrom() error = %v", err)
	}
	if cfg.DatabaseURL != values["DATABASE_URL_NEON"] {
		t.Errorf("DatabaseURL = %q, want DATABASE_URL_NEON", cfg.DatabaseURL)
	}
	if cfg.Port != "5000" {
		t.Errorf("Port = %q, want 5000", cfg.Port)
	}
}

func TestLoadFromRequiresDatabaseURL(t *testing.T) {
	_, err := LoadFrom(func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "database URL") {
		t.Fatalf("LoadFrom() error = %v, want database URL validation error", err)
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
