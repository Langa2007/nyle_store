package config

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                  string
	DatabaseTarget        string
	DatabaseURL           string
	RedisURL              string
	PublicAPIRateLimitMax int
	AllowedOrigins        []string
	JWTSecret             string
	JWTRefreshSecret      string
	JWTExpires            string
	GoogleClientID        string
	ResendAPIKey          string
	ResendFromEmail       string
	CloudinaryCloudName   string
	CloudinaryAPIKey      string
	CloudinaryAPISecret   string
	AdminEmail            string
	FrontendURL           string
	SellerFrontendURL     string
	VendorVerificationTTL time.Duration
	VendorMagicLinkTTL    time.Duration
	VendorLoginOTPTTL     time.Duration
}

func Load() (Config, error) {
	ignored, err := loadDotEnv(".env")
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("load .env: %w", err)
		}
		ignored, err = loadDotEnv("../.env")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("load ../.env: %w", err)
		}
	}
	if ignored > 0 {
		log.Printf("ignored %d malformed entries in environment file", ignored)
	}
	return LoadFrom(os.Getenv)
}

func loadDotEnv(path string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	ignored := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		key, value, valid := parseEnvLine(scanner.Text())
		if !valid {
			ignored++
			continue
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return ignored, fmt.Errorf("set environment variable %s: %w", key, err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return ignored, fmt.Errorf("read environment file: %w", err)
	}
	return ignored, nil
}

func parseEnvLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", true
	}
	line = strings.TrimPrefix(line, "export ")
	key, value, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if !validEnvKey(key) {
		return "", "", false
	}

	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return "", "", false
		}
		value = unquoted
	} else if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		value = value[1 : len(value)-1]
	} else if comment := strings.Index(value, " #"); comment >= 0 {
		value = strings.TrimSpace(value[:comment])
	}
	return key, value, true
}

func validEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, char := range key {
		valid := char == '_' ||
			(char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(i > 0 && char >= '0' && char <= '9')
		if !valid {
			return false
		}
	}
	return true
}

func LoadFrom(getenv func(string) string) (Config, error) {
	localURL := strings.TrimSpace(getenv("DATABASE_URL_LOCAL"))
	neonURL := strings.TrimSpace(getenv("DATABASE_URL_NEON"))
	target := strings.ToLower(strings.TrimSpace(getenv("DATABASE_TARGET")))
	if target == "" {
		switch {
		case neonURL != "":
			target = "neon"
		case localURL != "":
			target = "local"
		case strings.TrimSpace(getenv("DATABASE_URL")) != "":
			target = "default"
		}
	}

	sslMode := strings.TrimSpace(getenv("DATABASE_SSLMODE"))
	var rawDatabaseURL, dbUser, dbPassword, defaultSSLMode, sourceName string
	switch target {
	case "neon":
		rawDatabaseURL = neonURL
		defaultSSLMode = "require"
		sourceName = "DATABASE_URL_NEON"
	case "local":
		rawDatabaseURL = localURL
		dbUser = getenv("DATABASE_URL_LOCAL_USERNAME")
		dbPassword = getenv("DATABASE_URL_LOCAL_PASSWORD")
		defaultSSLMode = "disable"
		sourceName = "DATABASE_URL_LOCAL"
	case "default":
		rawDatabaseURL = strings.TrimSpace(getenv("DATABASE_URL"))
		defaultSSLMode = "require"
		sourceName = "DATABASE_URL"
	case "":
		return Config{}, fmt.Errorf("database URL is required (set DATABASE_URL_NEON, DATABASE_URL_LOCAL, or DATABASE_URL)")
	default:
		return Config{}, fmt.Errorf("DATABASE_TARGET must be local, neon, or default")
	}
	if rawDatabaseURL == "" {
		return Config{}, fmt.Errorf("%s is required for DATABASE_TARGET=%s", sourceName, target)
	}
	if sslMode == "" {
		sslMode = defaultSSLMode
	}
	databaseURL, err := normalizeDatabaseURL(rawDatabaseURL, dbUser, dbPassword, sslMode)
	if err != nil {
		return Config{}, fmt.Errorf("invalid database URL for target %s: %w", target, err)
	}

	port := strings.TrimSpace(getenv("PORT"))
	if port == "" {
		port = "5000"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, fmt.Errorf("PORT must be an integer between 1 and 65535")
	}

	publicRateLimit := 600
	if rawLimit := strings.TrimSpace(getenv("PUBLIC_API_RATE_LIMIT_MAX")); rawLimit != "" {
		publicRateLimit, err = strconv.Atoi(rawLimit)
		if err != nil || publicRateLimit < 1 {
			return Config{}, fmt.Errorf("PUBLIC_API_RATE_LIMIT_MAX must be a positive integer")
		}
	}

	verificationTTL, err := durationFrom(getenv, "VERIF_DURATION_HOURS", 24, time.Hour)
	if err != nil {
		return Config{}, err
	}
	magicLinkTTL, err := durationFrom(getenv, "MAGIC_LINK_DURATION_MINUTES", 20, time.Minute)
	if err != nil {
		return Config{}, err
	}
	loginOTPTTL, err := durationFrom(getenv, "LOGIN_OTP_DURATION_MINUTES", 10, time.Minute)
	if err != nil {
		return Config{}, err
	}

	origins := []string{
		getenv("FRONTEND_URL"),
		getenv("ADMIN_URL"),
		getenv("MOBILE_URL"),
		"https://nyle-store.onrender.com",
		"https://nyle-admin.vercel.app",
		"https://nyle-luxe.vercel.app",
		"https://nyle-mobile.vercel.app",
	}

	return Config{
		Port:                  port,
		DatabaseTarget:        target,
		DatabaseURL:           databaseURL,
		RedisURL:              firstNonEmpty(getenv("REDIS_URL"), "redis://127.0.0.1:6379"),
		PublicAPIRateLimitMax: publicRateLimit,
		AllowedOrigins:        nonEmpty(origins),
		JWTSecret:             strings.TrimSpace(getenv("JWT_SECRET")),
		JWTRefreshSecret:      strings.TrimSpace(getenv("JWT_REFRESH_SECRET")),
		JWTExpires:            firstNonEmpty(getenv("JWT_EXPIRES"), "2h"),
		GoogleClientID:        strings.TrimSpace(getenv("GOOGLE_CLIENT_ID")),
		ResendAPIKey:          strings.TrimSpace(getenv("RESEND_API_KEY")),
		ResendFromEmail:       firstNonEmpty(getenv("RESEND_FROM_EMAIL"), "Nyle Store <onboarding@resend.dev>"),
		CloudinaryCloudName:   strings.TrimSpace(getenv("CLOUDINARY_CLOUD_NAME")),
		CloudinaryAPIKey:      strings.TrimSpace(getenv("CLOUDINARY_API_KEY")),
		CloudinaryAPISecret:   strings.TrimSpace(getenv("CLOUDINARY_API_SECRET")),
		AdminEmail:            strings.TrimSpace(getenv("ADMIN_EMAIL")),
		FrontendURL:           firstNonEmpty(getenv("FRONTEND_URL"), "https://nyle-luxe.vercel.app"),
		SellerFrontendURL:     firstNonEmpty(getenv("SELLER_FRONTEND_URL"), "https://nyle-luxe.vercel.app"),
		VendorVerificationTTL: verificationTTL,
		VendorMagicLinkTTL:    magicLinkTTL,
		VendorLoginOTPTTL:     loginOTPTTL,
	}, nil
}

func durationFrom(getenv func(string) string, key string, defaultValue int, unit time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return time.Duration(defaultValue) * unit, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return time.Duration(value) * unit, nil
}

func normalizeDatabaseURL(raw, username, password, sslMode string) (string, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "jdbc:")
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return "", fmt.Errorf("expected a postgres or postgresql URL")
	}
	if username = strings.TrimSpace(username); parsed.User == nil && username != "" {
		if password != "" {
			parsed.User = url.UserPassword(username, password)
		} else {
			parsed.User = url.User(username)
		}
	}
	query := parsed.Query()
	query.Set("sslmode", sslMode)
	query.Set("search_path", "public")
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func nonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}
