package content_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/locations"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
	"github.com/langa2007/nyle_store/backend-go/internal/publiccontent"
)

const contentTestJWTSecret = "public-content-integration-test-signing-key"

type contentTestEnvironment struct {
	db         *sql.DB
	server     *httptest.Server
	adminToken string
	email      *contentTestEmailSender
}

type contentTestEmailSender struct {
	mu     sync.Mutex
	emails []auth.Email
}

func (sender *contentTestEmailSender) Send(_ context.Context, email auth.Email) error {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	sender.emails = append(sender.emails, email)
	return nil
}

func (sender *contentTestEmailSender) count() int {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	return len(sender.emails)
}

func newContentTestEnvironment(t *testing.T) *contentTestEnvironment {
	t.Helper()

	dsn := os.Getenv("NYLE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NYLE_TEST_DATABASE_URL to run public-content PostgreSQL integration tests")
	}

	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("open test database")
	}
	if err := adminDB.Ping(); err != nil {
		_ = adminDB.Close()
		t.Fatal("connect to test database")
	}

	schema := fmt.Sprintf("content_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		_ = adminDB.Close()
		t.Fatal("create isolated content test schema")
	}

	testURL, err := url.Parse(dsn)
	if err != nil {
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		_ = adminDB.Close()
		t.Fatal("parse test database URL")
	}
	query := testURL.Query()
	query.Set("search_path", schema)
	testURL.RawQuery = query.Encode()
	db, err := sql.Open("pgx", testURL.String())
	if err != nil {
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		_ = adminDB.Close()
		t.Fatal("open isolated content test database")
	}
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		_ = adminDB.Close()
		t.Fatal("connect to isolated content test database")
	}

	createContentTestTables(t, db)
	if err := publiccontent.EnsureSchema(context.Background(), db); err != nil {
		t.Fatalf("initialize isolated public-content schema: %v", err)
	}

	email := &contentTestEmailSender{}
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        contentTestJWTSecret,
		JWTRefreshSecret: "public-content-integration-test-refresh-key",
		JWTExpires:       "2h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatal("construct test auth service")
	}
	contentService, err := publiccontent.NewService(db, email, publiccontent.RouteOptions{
		VerifyAdmin: authService.VerifyAdmin,
	})
	if err != nil {
		t.Fatal("construct public-content service")
	}
	locationService, err := locations.NewService(db, authService.LocationAuth)
	if err != nil {
		t.Fatal("construct location service")
	}
	handler := platform.NewHandler(config.Config{}, contentService, locationService)
	server := httptest.NewServer(handler)
	adminToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id": 1, "email": "admin@example.test", "is_admin": true,
	}).SignedString([]byte(contentTestJWTSecret))
	if err != nil {
		server.Close()
		t.Fatal("sign test administrator token")
	}

	t.Cleanup(func() {
		server.Close()
		_ = db.Close()
		if _, err := adminDB.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error("drop isolated content test schema")
		}
		_ = adminDB.Close()
	})
	return &contentTestEnvironment{
		db: db, server: server, adminToken: adminToken, email: email,
	}
}

func createContentTestTables(t *testing.T, db *sql.DB) {
	t.Helper()
	statements := []string{
		`CREATE TABLE users (
			id SERIAL PRIMARY KEY,
			email TEXT,
			is_admin BOOLEAN NOT NULL DEFAULT false
		)`,
		`INSERT INTO users (email, is_admin) VALUES ('admin@example.test', true)`,
		`CREATE TABLE faqs (
			id SERIAL PRIMARY KEY,
			question TEXT NOT NULL,
			answer TEXT NOT NULL,
			category TEXT,
			order_index INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMP NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE reported_issues (
			id SERIAL PRIMARY KEY,
			reporter_name TEXT,
			reporter_email TEXT NOT NULL,
			reporter_phone TEXT,
			issue_category_id INTEGER NOT NULL,
			issue_title TEXT NOT NULL,
			description TEXT NOT NULL,
			url TEXT,
			status TEXT NOT NULL DEFAULT 'open',
			resolution_message TEXT,
			created_at TIMESTAMP NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMP NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE store_reviews (
			id SERIAL PRIMARY KEY,
			reviewer_name TEXT NOT NULL,
			reviewer_email TEXT NOT NULL,
			feedback_changes TEXT NOT NULL,
			would_recommend BOOLEAN NOT NULL,
			general_thoughts TEXT NOT NULL,
			rating INTEGER,
			status TEXT NOT NULL DEFAULT 'pending',
			created_at TIMESTAMP NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMP NOT NULL DEFAULT NOW()
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal("create isolated content test tables")
		}
	}
}

func (env *contentTestEnvironment) request(
	t *testing.T,
	method string,
	path string,
	body string,
	admin bool,
) (int, http.Header, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, err := http.NewRequest(method, env.server.URL+path, reader)
	if err != nil {
		t.Fatal("build integration request")
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if admin {
		request.Header.Set("Authorization", "Bearer "+env.adminToken)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal("send integration request")
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal("read integration response")
	}
	return response.StatusCode, response.Header, responseBody
}

func decodeContentResponse(t *testing.T, body []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("decode integration response: %s", string(body))
	}
}
