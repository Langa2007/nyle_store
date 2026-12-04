package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

type capturedEmailSender struct {
	mu     sync.Mutex
	emails []Email
}

func (s *capturedEmailSender) Send(_ context.Context, email Email) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emails = append(s.emails, email)
	return nil
}

func (s *capturedEmailSender) lastEmail(t *testing.T) Email {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.emails) == 0 {
		t.Fatal("expected an email to be sent")
	}
	return s.emails[len(s.emails)-1]
}

type authTestEnvironment struct {
	db      *sql.DB
	server  *httptest.Server
	email   *capturedEmailSender
	service *Service
}

func newAuthTestEnvironment(t *testing.T) *authTestEnvironment {
	t.Helper()
	dsn := os.Getenv("NYLE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NYLE_TEST_DATABASE_URL to run PostgreSQL authentication integration tests")
	}
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := adminDB.Ping(); err != nil {
		adminDB.Close()
		t.Fatalf("connect to test database: %v", err)
	}
	schema := fmt.Sprintf("auth_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		adminDB.Close()
		t.Fatalf("create isolated schema: %v", err)
	}
	testURL, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	query := testURL.Query()
	query.Set("search_path", schema)
	testURL.RawQuery = query.Encode()
	db, err := sql.Open("pgx", testURL.String())
	if err != nil {
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		adminDB.Close()
		t.Fatalf("open isolated test database: %v", err)
	}
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		db.Close()
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		adminDB.Close()
		t.Fatalf("connect to isolated test database: %v", err)
	}
	createAuthTestTables(t, db)
	if err := EnsureSchema(context.Background(), db); err != nil {
		t.Fatalf("apply auth schema: %v", err)
	}
	email := &capturedEmailSender{}
	cfg := config.Config{
		JWTSecret:             "test-access-signing-key",
		JWTRefreshSecret:      "test-refresh-signing-key",
		JWTExpires:            "2h",
		ResendFromEmail:       "Nyle Store <onboarding@resend.dev>",
		FrontendURL:           "https://store.example.test",
		VendorVerificationTTL: 24 * time.Hour,
		VendorMagicLinkTTL:    20 * time.Minute,
		VendorLoginOTPTTL:     10 * time.Minute,
	}
	service, err := NewService(db, cfg, Limiters{}, email)
	if err != nil {
		t.Fatalf("construct auth service: %v", err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(func() {
		server.Close()
		db.Close()
		if _, err := adminDB.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop isolated test schema: %v", err)
		}
		adminDB.Close()
	})
	return &authTestEnvironment{db: db, server: server, email: email, service: service}
}

func createAuthTestTables(t *testing.T, db *sql.DB) {
	t.Helper()
	statements := []string{
		`CREATE TABLE users (
			id SERIAL PRIMARY KEY, name TEXT, email TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL, is_admin BOOLEAN NOT NULL DEFAULT false,
			created_at TIMESTAMP NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE vendors (
			id SERIAL PRIMARY KEY, legal_name TEXT NOT NULL, company_name TEXT NOT NULL,
			contact_person TEXT, email TEXT NOT NULL UNIQUE, phone TEXT, address TEXT,
			country TEXT, business_type TEXT, password TEXT NOT NULL, status TEXT NOT NULL,
			is_verified BOOLEAN NOT NULL DEFAULT false, verification_token TEXT,
			verification_expires TIMESTAMP
		)`,
		`CREATE TABLE products (
			id SERIAL PRIMARY KEY, vendor_id INTEGER NOT NULL, name TEXT NOT NULL,
			status TEXT NOT NULL, rejection_reason TEXT, updated_at TIMESTAMP DEFAULT NOW(),
			approved_at TIMESTAMP
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create test schema: %v", err)
		}
	}
}

func postAuthJSON(t *testing.T, endpoint, path string, body any, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	request, err := http.NewRequest(http.MethodPost, endpoint+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("send request to %s: %v", path, err)
	}
	return response
}

func getAuth(t *testing.T, endpoint, path string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, endpoint+path, nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("send request to %s: %v", path, err)
	}
	return response
}

func decodeAuthResponse(t *testing.T, response *http.Response, target any) {
	t.Helper()
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func requireStatus(t *testing.T, response *http.Response, want int) {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != want {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("HTTP status = %d, want %d; body=%s", response.StatusCode, want, body)
	}
}

func responseCookie(t *testing.T, response *http.Response, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("response did not set cookie %q", name)
	return nil
}

func verificationCode(t *testing.T, body string) string {
	t.Helper()
	match := regexp.MustCompile(`<h1>([0-9]{6})</h1>`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("email did not contain a six-digit verification code: %s", body)
	}
	return match[1]
}

func magicLinkToken(t *testing.T, body string) string {
	t.Helper()
	match := regexp.MustCompile(`href="([^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("email did not contain a magic login link: %s", body)
	}
	link, err := url.Parse(html.UnescapeString(match[1]))
	if err != nil {
		t.Fatalf("parse magic login link: %v", err)
	}
	return link.Query().Get("token")
}
