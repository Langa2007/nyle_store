package platform

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

func TestHealthAndWelcomeRoutes(t *testing.T) {
	handler := NewHandler(config.Config{AllowedOrigins: []string{"http://localhost:5174"}})

	tests := []struct {
		path string
		body string
	}{
		{path: "/", body: "Welcome to Nyle Store API "},
		{path: "/api", body: "API is running..."},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", recorder.Code)
			}
			if recorder.Body.String() != tt.body {
				t.Errorf("body = %q, want %q", recorder.Body.String(), tt.body)
			}
		})
	}
}

func TestHealthEndpointsOverHTTP(t *testing.T) {
	server := httptest.NewServer(NewHandler(config.Config{}))
	defer server.Close()

	for _, path := range []string{"/", "/api"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		if err := response.Body.Close(); err != nil {
			t.Errorf("close response body for %s: %v", path, err)
		}
		if response.StatusCode != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", path, response.StatusCode)
		}
	}
}

func TestPreflightAllowsConfiguredLocalOrigins(t *testing.T) {
	handler := NewHandler(config.Config{AllowedOrigins: []string{"https://store.example"}})
	request := httptest.NewRequest(http.MethodOptions, "/api/products", nil)
	request.Header.Set("Origin", "http://localhost:5174")
	request.Header.Set("Access-Control-Request-Method", http.MethodPost)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5174" {
		t.Errorf("allow-origin = %q", got)
	}
	if got := recorder.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("allow-credentials = %q, want true", got)
	}
}

func TestDisallowedOriginReturnsExplicitError(t *testing.T) {
	handler := NewHandler(config.Config{})
	request := httptest.NewRequest(http.MethodGet, "/api", nil)
	request.Header.Set("Origin", "https://not-allowed.example")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if !strings.Contains(body["details"], "Not allowed by CORS") {
		t.Errorf("details = %q, want CORS rejection", body["details"])
	}
}

func TestPublicRateLimitAppliesOnlyToUnsafeNonAuthAPIRequests(t *testing.T) {
	handler := NewHandler(config.Config{PublicAPIRateLimitMax: 1})

	for range 2 {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("safe health request status = %d, want 200", recorder.Code)
		}
	}

	for range 2 {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
		if recorder.Code == http.StatusTooManyRequests {
			t.Fatal("auth path should be excluded from the global public limiter")
		}
	}

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/api/mutate", nil))
	if first.Header().Get("RateLimit-Limit") != "1" {
		t.Fatalf("first public request limit header = %q, want 1", first.Header().Get("RateLimit-Limit"))
	}

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/api/mutate", nil))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second public request status = %d, want 429", second.Code)
	}
	if got := second.Header().Get("RateLimit-Remaining"); got != "0" {
		t.Errorf("remaining header = %q, want 0", got)
	}
}

func TestClientIPUsesForwardedChainAndIgnoresCustomClientHeader(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/mutate", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	request.Header.Set("X-Forwarded-For", "198.51.100.5, 192.0.2.20")
	request.Header.Set("X-Client-IP", "203.0.113.99")

	if got := clientIP(request); got != "192.0.2.20" {
		t.Errorf("clientIP() = %q, want nearest forwarded address", got)
	}
}
