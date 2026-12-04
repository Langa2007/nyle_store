package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

const (
	testAccessSecret  = "admin-notification-access-secret"
	testRefreshSecret = "admin-notification-refresh-secret"
)

func TestSummaryRequiresAdminAndReturnsCounts(t *testing.T) {
	handler, db, mock := newNotificationTestHandler(t)
	defer db.Close()

	noToken := httptest.NewRecorder()
	handler.ServeHTTP(noToken, httptest.NewRequest(
		http.MethodGet, "/api/admin/notifications/summary", nil,
	))
	if noToken.Code != http.StatusUnauthorized {
		t.Fatalf("no-token status = %d, want 401", noToken.Code)
	}

	nonAdminToken := notificationToken(t, false)
	nonAdminRequest := httptest.NewRequest(
		http.MethodGet, "/api/admin/notifications/summary", nil,
	)
	nonAdminRequest.Header.Set("Authorization", "Bearer "+nonAdminToken)
	nonAdmin := httptest.NewRecorder()
	handler.ServeHTTP(nonAdmin, nonAdminRequest)
	if nonAdmin.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", nonAdmin.Code)
	}

	mock.ExpectQuery(`(?s)SELECT\s+\(SELECT COUNT\(\*\) FROM vendors.*FROM store_reviews`).
		WillReturnRows(sqlmock.NewRows([]string{
			"pending_vendors", "pending_partners", "pending_orders",
			"open_support_messages", "open_reported_issues", "pending_reviews",
		}).AddRow(2, 3, 5, 7, 11, 13))
	adminRequest := httptest.NewRequest(
		http.MethodGet, "/api/admin/notifications/summary", nil,
	)
	adminRequest.Header.Set("Authorization", "Bearer "+notificationToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, adminRequest)

	if response.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Success bool             `json:"success"`
		Total   int64            `json:"total"`
		Details map[string]int64 `json:"details"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode summary response: %v", err)
	}
	if !body.Success || body.Total != 41 {
		t.Fatalf("summary success/total = %v/%d, want true/41", body.Success, body.Total)
	}
	want := map[string]int64{
		"pendingVendors": 2, "pendingPartners": 3, "pendingOrders": 5,
		"openSupportMessages": 7, "openReportedIssues": 11, "pendingReviews": 13,
	}
	for key, count := range want {
		if body.Details[key] != count {
			t.Errorf("details[%q] = %d, want %d", key, body.Details[key], count)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestSummaryReturnsExpressCompatibleDatabaseError(t *testing.T) {
	handler, db, mock := newNotificationTestHandler(t)
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT\s+\(SELECT COUNT\(\*\) FROM vendors.*FROM store_reviews`).
		WillReturnError(errors.New("database unavailable"))

	request := httptest.NewRequest(
		http.MethodGet, "/api/admin/notifications/summary", nil,
	)
	request.Header.Set("Authorization", "Bearer "+notificationToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("database failure status = %d, want 500", response.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode database error response: %v", err)
	}
	if body["error"] != "Failed to fetch admin notifications summary" {
		t.Errorf("database error message = %q", body["error"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestNewNotificationServiceRequiresDependencies(t *testing.T) {
	if _, err := NewNotificationService(nil, func(next http.Handler) http.Handler { return next }); err == nil {
		t.Fatal("NewNotificationService(nil, authorize) unexpectedly succeeded")
	}
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()
	if _, err := NewNotificationService(db, nil); err == nil {
		t.Fatal("NewNotificationService(db, nil) unexpectedly succeeded")
	}
}

func newNotificationTestHandler(t *testing.T) (http.Handler, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	cfg := config.Config{
		JWTSecret:        testAccessSecret,
		JWTRefreshSecret: testRefreshSecret,
		JWTExpires:       "1h",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	notifications, err := NewNotificationService(db, authService.VerifyAdmin)
	if err != nil {
		t.Fatalf("create admin notification service: %v", err)
	}
	return platform.NewHandler(cfg, authService, notifications), db, mock
}

func notificationToken(t *testing.T, isAdmin bool) string {
	t.Helper()
	claims := jwt.MapClaims{
		"is_admin": isAdmin,
		"exp":      time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	value, err := token.SignedString([]byte(testAccessSecret))
	if err != nil {
		t.Fatalf("sign test token: %v", err)
	}
	return value
}
