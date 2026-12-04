package vendor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

const vendorApprovalTestSecret = "vendor-approval-test-secret"

type approvalEmailRecorder struct {
	emails []auth.Email
	err    error
}

func (recorder *approvalEmailRecorder) Send(_ context.Context, email auth.Email) error {
	recorder.emails = append(recorder.emails, email)
	return recorder.err
}

func newApprovalTestHandler(t *testing.T, db *sql.DB, sender auth.EmailSender) http.Handler {
	t.Helper()
	cfg := config.Config{
		JWTSecret:        vendorApprovalTestSecret,
		JWTRefreshSecret: "vendor-approval-test-refresh-secret",
		JWTExpires:       "1h",
		FrontendURL:      "https://seller.example.test",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	service, err := NewApprovalService(
		db,
		authService.VerifyAdmin,
		ApprovalLimiters{},
		sender,
		cfg.FrontendURL,
	)
	if err != nil {
		t.Fatalf("create vendor approval service: %v", err)
	}
	return platform.NewHandler(cfg, service)
}

func vendorApprovalToken(t *testing.T, isAdmin bool) string {
	t.Helper()
	claims := jwt.MapClaims{
		"is_admin": isAdmin,
		"exp":      time.Now().Add(time.Hour).Unix(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(vendorApprovalTestSecret))
	if err != nil {
		t.Fatalf("sign admin token: %v", err)
	}
	return token
}

func TestVendorApprovalRoutesRequireAdmin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	handler := newApprovalTestHandler(t, db, &approvalEmailRecorder{})
	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/vendors/pending"},
		{http.MethodPut, "/api/vendors/12/approve"},
		{http.MethodPut, "/api/vendors/12/reject"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusUnauthorized, response.Body.String())
			}
		})
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unauthenticated requests reached database: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/vendors/pending", nil)
	request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, false))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-admin got status %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("non-admin request reached database: %v", err)
	}
}

func TestPendingVendorsReturnsMountedRouteContract(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT id, legal_name, company_name, email, status, is_verified FROM vendors WHERE status = 'pending'").
		WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name", "company_name", "email", "status", "is_verified"}).
			AddRow(12, "Vendor Legal", "Vendor Co", "vendor@example.test", "pending", true))

	handler := newApprovalTestHandler(t, db, &approvalEmailRecorder{})
	request := httptest.NewRequest(http.MethodGet, "/api/vendors/pending", nil)
	request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}

	var body []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body) != 1 ||
		body[0]["id"] != float64(12) ||
		body[0]["legal_name"] != "Vendor Legal" ||
		body[0]["company_name"] != "Vendor Co" ||
		body[0]["email"] != "vendor@example.test" ||
		body[0]["status"] != "pending" ||
		body[0]["is_verified"] != true {
		t.Fatalf("unexpected pending vendors response: %#v", body)
	}
	if len(body[0]) != 6 {
		t.Fatalf("response includes fields outside the Express SELECT: %#v", body[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorApprovalUpdatesStatusAndAttemptsMatchingEmail(t *testing.T) {
	for _, test := range []struct {
		name        string
		path        string
		state       string
		message     string
		subject     string
		htmlSnippet string
	}{
		{
			name:        "approve",
			path:        "/api/vendors/12/approve",
			state:       "approved",
			message:     "Vendor approved and email sent",
			subject:     "Your Nyle Store Vendor Account Has Been Approved ",
			htmlSnippet: "https://seller.example.test/vendor/login",
		},
		{
			name:        "reject",
			path:        "/api/vendors/12/reject",
			state:       "rejected",
			message:     "Vendor rejected and email sent",
			subject:     "Nyle Store Vendor Application Update",
			htmlSnippet: "Application Review Complete",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("create sqlmock: %v", err)
			}
			defer db.Close()
			mock.ExpectQuery("UPDATE vendors SET status = '" + test.state + "' WHERE id = \\$1 RETURNING email").
				WithArgs("12").
				WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("vendor@example.test"))

			sender := &approvalEmailRecorder{}
			handler := newApprovalTestHandler(t, db, sender)
			request := httptest.NewRequest(http.MethodPut, test.path, nil)
			request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, true))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body["message"] != test.message {
				t.Fatalf("unexpected response: %#v", body)
			}
			if len(sender.emails) != 1 {
				t.Fatalf("got %d emails, want 1", len(sender.emails))
			}
			email := sender.emails[0]
			if email.To != "vendor@example.test" || email.Subject != test.subject || !strings.Contains(email.HTML, test.htmlSnippet) {
				t.Fatalf("unexpected status email: %#v", email)
			}
			if email.From != defaultLeadEmailFrom {
				t.Fatalf("got email from %q, want %q", email.From, defaultLeadEmailFrom)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("database expectations: %v", err)
			}
		})
	}
}

func TestVendorApprovalEmailFailureDoesNotChangeResponse(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("UPDATE vendors SET status = 'approved' WHERE id = \\$1 RETURNING email").
		WithArgs("12").
		WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("vendor@example.test"))

	sender := &approvalEmailRecorder{err: errors.New("provider unavailable")}
	handler := newApprovalTestHandler(t, db, sender)
	request := httptest.NewRequest(http.MethodPut, "/api/vendors/12/approve", nil)
	request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor approved and email sent") {
		t.Fatalf("email failure changed Express response: status=%d body=%s", response.Code, response.Body.String())
	}
	if len(sender.emails) != 1 {
		t.Fatalf("got %d email attempts, want 1", len(sender.emails))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorApprovalRoutesReturnSourceErrorContracts(t *testing.T) {
	t.Run("pending query", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("create sqlmock: %v", err)
		}
		defer db.Close()
		mock.ExpectQuery("SELECT id, legal_name, company_name, email, status, is_verified FROM vendors WHERE status = 'pending'").
			WillReturnError(errors.New("database unavailable"))
		handler := newApprovalTestHandler(t, db, &approvalEmailRecorder{})
		request := httptest.NewRequest(http.MethodGet, "/api/vendors/pending", nil)
		request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, true))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "Error fetching pending vendors") {
			t.Fatalf("unexpected query failure: status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("database expectations: %v", err)
		}
	})

	t.Run("status update", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("create sqlmock: %v", err)
		}
		defer db.Close()
		mock.ExpectQuery("UPDATE vendors SET status = 'rejected' WHERE id = \\$1 RETURNING email").
			WithArgs("12").
			WillReturnError(errors.New("database unavailable"))
		handler := newApprovalTestHandler(t, db, &approvalEmailRecorder{})
		request := httptest.NewRequest(http.MethodPut, "/api/vendors/12/reject", nil)
		request.Header.Set("Authorization", "Bearer "+vendorApprovalToken(t, true))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "Error rejecting vendor") {
			t.Fatalf("unexpected update failure: status=%d body=%s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("database expectations: %v", err)
		}
	})
}
