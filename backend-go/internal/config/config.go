package config

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port           string
	DatabaseURL    string
	RedisURL       string
	AllowedOrigins []string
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
	databaseURL := firstNonEmpty(
		getenv("DATABASE_URL_NEON"),
		getenv("DATABASE_URL_LOCAL"),
		getenv("DATABASE_URL"),
	)
	if databaseURL == "" {
		return Config{}, fmt.Errorf("database URL is required (DATABASE_URL_NEON, DATABASE_URL_LOCAL, or DATABASE_URL)")
	}

	port := strings.TrimSpace(getenv("PORT"))
	if port == "" {
		port = "5000"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, fmt.Errorf("PORT must be an integer between 1 and 65535")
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
		Port:           port,
		DatabaseURL:    databaseURL,
		RedisURL:       firstNonEmpty(getenv("REDIS_URL"), "redis://127.0.0.1:6379"),
		AllowedOrigins: nonEmpty(origins),
	}, nil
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
