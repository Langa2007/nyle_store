package vendor

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

const legacyRouteTestSecret = "vendor-test-secret"

func legacyRouteTestHandler(t *testing.T, db *sql.DB, limiters Limiters) http.Handler {
	t.Helper()
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        legacyRouteTestSecret,
		JWTRefreshSecret: "vendor-test-refresh-secret",
		JWTExpires:       "1h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	limiters.AdminAuth = authService.VerifyAdmin
	service, err := NewService(db, authService.VendorAuth, limiters)
	if err != nil {
		t.Fatalf("create vendor service: %v", err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return mux
}

func legacyRouteToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	claims["exp"] = time.Now().Add(time.Hour).Unix()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(legacyRouteTestSecret))
	if err != nil {
		t.Fatalf("sign legacy route token: %v", err)
	}
	return token
}

func TestLegacyVendorRoutesApplyAndReadVendorProfile(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	applyLimiterCalls := 0
	handler := legacyRouteTestHandler(t, db, Limiters{
		Apply: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				applyLimiterCalls++
				next.ServeHTTP(w, r)
			})
		},
	})

	mock.ExpectQuery(`INSERT INTO vendors \(legal_name, company_name, email, phone, address, status\)`).
		WithArgs("Northwind", "northwind@example.test", "555-0100", "1 Main St").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "phone", "address", "status", "created_at"}).
			AddRow(17, "Northwind", "northwind@example.test", "555-0100", "1 Main St", "pending", time.Unix(1, 0)))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/vendors/apply", strings.NewReader(
		`{"name":"Northwind","email":"northwind@example.test","phone":"555-0100","address":"1 Main St"}`,
	)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), "Application received. Awaiting approval.") {
		t.Fatalf("vendor application response = %d %s", response.Code, response.Body.String())
	}
	var applied map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode vendor application: %v", err)
	}
	if applied["vendor"].(map[string]any)["name"] != "Northwind" || applyLimiterCalls != 1 {
		t.Fatalf("unexpected application response or limiter calls: %#v calls=%d", applied, applyLimiterCalls)
	}

	mock.ExpectQuery(`SELECT id, legal_name AS name, company_name, contact_person, email, phone, address,\s+country, business_type, status, is_verified, created_at\s+FROM vendors\s+WHERE id = \$1`).
		WithArgs(float64(17)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "company_name", "contact_person", "email", "phone", "address", "country", "business_type", "status", "is_verified", "created_at"}).
			AddRow(17, "Northwind", "Northwind LLC", nil, "northwind@example.test", "555-0100", "1 Main St", nil, nil, "pending", false, time.Unix(1, 0)))
	request := httptest.NewRequest(http.MethodGet, "/api/vendors/me", nil)
	request.Header.Set("Authorization", "Bearer "+legacyRouteToken(t, jwt.MapClaims{"vendor_id": 17, "role": "vendor"}))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "password") {
		t.Fatalf("vendor profile response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestLegacyVendorListRequiresAdministrator(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := legacyRouteTestHandler(t, db, Limiters{})
	request := httptest.NewRequest(http.MethodGet, "/api/vendors/", nil)
	request.Header.Set("Authorization", "Bearer "+legacyRouteToken(t, jwt.MapClaims{"is_admin": false}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-admin vendor list status = %d, want 403; body=%s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("non-admin request reached database: %v", err)
	}

	mock.ExpectQuery(`SELECT id, legal_name AS name, company_name, contact_person, email, phone, address,\s+country, business_type, status, is_verified, created_at\s+FROM vendors\s+ORDER BY created_at DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "company_name", "contact_person", "email", "phone", "address", "country", "business_type", "status", "is_verified", "created_at"}).
			AddRow(19, "Northwind", "Northwind LLC", nil, "northwind@example.test", "555-0100", "1 Main St", nil, nil, "pending", false, time.Unix(1, 0)))
	request = httptest.NewRequest(http.MethodGet, "/api/vendors", nil)
	request.Header.Set("Authorization", "Bearer "+legacyRouteToken(t, jwt.MapClaims{"is_admin": true}))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"name":"Northwind"`) {
		t.Fatalf("admin vendor list response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}
