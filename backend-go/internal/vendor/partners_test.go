package vendor

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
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

var partnerColumns = []string{
	"id", "partner_type", "partnership_tier", "organization_name", "registration_number",
	"year_established", "business_size", "website", "linkedin", "full_name", "job_title",
	"email", "phone", "alternative_phone", "country", "city", "address", "description",
	"services", "target_markets", "key_clients", "annual_revenue", "countries_of_operation",
	"partnership_goals", "expected_volume", "integration_timeline", "additional_info",
	"status", "created_at", "contacted_at", "contacted_by", "termination_reason",
	"termination_notice_sent_at", "termination_deadline", "terminated_at",
}

type capturedPartnerEmailSender struct {
	emails chan auth.Email
	err    error
}

func (sender *capturedPartnerEmailSender) Send(_ context.Context, email auth.Email) error {
	if sender.emails != nil {
		sender.emails <- email
	}
	return sender.err
}

func newPartnerTestHandler(t *testing.T, db *sql.DB, sender auth.EmailSender) http.Handler {
	t.Helper()
	cfg := config.Config{
		JWTSecret:        "partner-test-signing-key",
		JWTRefreshSecret: "partner-test-refresh-key",
		JWTExpires:       "1h",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	partnerService, err := NewPartnerService(db, authService.VerifyAdmin, sender)
	if err != nil {
		t.Fatalf("create partner service: %v", err)
	}
	return platform.NewHandler(cfg, partnerService)
}

func partnerAdminToken(t *testing.T) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id":       7,
		"is_admin": true,
		"exp":      time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("partner-test-signing-key"))
	if err != nil {
		t.Fatalf("sign partner admin token: %v", err)
	}
	return token
}

func partnerAdminRequestWithToken(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Authorization", "Bearer "+partnerAdminToken(t))
	request.Header.Set("Content-Type", "application/json")
	return request
}

func TestPartnerRoutesAreMountedAndAdminRoutesRequireAdministrator(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/partners/apply", bytes.NewBufferString(`{}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("public apply route returned %d, want %d", response.Code, http.StatusBadRequest)
	}

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/partners/applications"},
		{http.MethodPut, "/api/partners/applications/41/contacted"},
		{http.MethodPut, "/api/partners/applications/41/status"},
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
		t.Fatalf("unexpected database calls: %v", err)
	}
}

func TestPartnerApplyValidatesRequiredFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})

	for _, body := range []string{
		`{}`,
		`{"organizationName":"Acme","email":"a@example.test"}`,
		`{"organizationName":"Acme","fullName":"Amina"}`,
		`{"organizationName":"","fullName":"Amina","email":"a@example.test"}`,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/partners/apply", bytes.NewBufferString(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("body %s: got status %d, want %d; response=%s", body, response.Code, http.StatusBadRequest, response.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database calls: %v", err)
	}
}

func TestPartnerApplyPersistsApplicationAndSendsBestEffortConfirmation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	sender := &capturedPartnerEmailSender{emails: make(chan auth.Email, 1), err: errors.New("provider unavailable")}
	handler := newPartnerTestHandler(t, db, sender)

	args := []any{
		"reseller", "gold", "Example <Org>", "REG-10", "2015", "11-50",
		"https://example.test", "https://linkedin.test", "Amina", "CEO", "amina@example.test",
		"555-0101", nil, "KE", "Nairobi", nil, "Logistics provider", `["delivery"]`,
		`["east-africa"]`, nil, "10m", `["KE","UG"]`, "Expand", "100", "Q3", nil,
	}
	expectedArgs := make([]driver.Value, len(args))
	for i := range args {
		expectedArgs[i] = args[i]
	}
	createdAt := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO partner_applications").WithArgs(expectedArgs...).WillReturnRows(
		sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example <Org>", "REG-10", "2015", "11-50",
			"https://example.test", "https://linkedin.test", "Amina", "CEO", "amina@example.test",
			"555-0101", nil, "KE", "Nairobi", nil, "Logistics provider", []byte(`["delivery"]`),
			[]byte(`["east-africa"]`), nil, "10m", []byte(`["KE","UG"]`), "Expand", "100",
			"Q3", nil, "pending", createdAt, nil, nil, nil, nil, nil, nil,
		),
	)
	body := `{
		"partnerType":"reseller","partnershipTier":"gold","organizationName":"Example <Org>",
		"registrationNumber":"REG-10","yearEstablished":"2015","businessSize":"11-50",
		"website":"https://example.test","linkedin":"https://linkedin.test","fullName":"Amina",
		"jobTitle":"CEO","email":"amina@example.test","phone":"555-0101","country":"KE",
		"city":"Nairobi","description":"Logistics provider","services":["delivery"],
		"targetMarkets":["east-africa"],"annualRevenue":"10m","countriesOfOperation":["KE","UG"],
		"partnershipGoals":"Expand","expectedVolume":"100","integrationTimeline":"Q3"
	}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/partners/apply", bytes.NewBufferString(body)))
	if response.Code != http.StatusCreated {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusCreated, response.Body.String())
	}
	var result struct {
		Success bool           `json:"success"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !result.Success || result.Message != "Application submitted successfully." {
		t.Fatalf("unexpected response envelope: %+v", result)
	}
	if result.Data["organization_name"] != "Example <Org>" {
		t.Fatalf("created row missing from response: %+v", result.Data)
	}
	services, ok := result.Data["services"].([]any)
	if !ok || len(services) != 1 || services[0] != "delivery" {
		t.Fatalf("JSONB fields were not returned as JSON values: %#v", result.Data["services"])
	}
	select {
	case email := <-sender.emails:
		if email.To != "amina@example.test" || email.From != partnerEmailFrom ||
			email.Subject != "Partnership Application Received - Example <Org>" {
			t.Fatalf("unexpected confirmation email: %+v", email)
		}
		if !bytes.Contains([]byte(email.HTML), []byte("&lt;Org&gt;")) {
			t.Fatalf("application email did not escape user input: %s", email.HTML)
		}
	default:
		t.Fatal("confirmation email was not attempted")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestPartnerAdminListFinalizesExpiredTerminationsAndOrdersResults(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})

	mock.ExpectExec("UPDATE partner_applications\\s+SET status = 'terminated'").
		WillReturnResult(sqlmock.NewResult(0, 1))
	createdAt := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT \\* FROM partner_applications ORDER BY created_at DESC").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"terminated", createdAt, createdAt, int64(7), "policy", createdAt, createdAt, createdAt,
		))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodGet, "/api/partners/applications", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var result struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if !result.Success || len(result.Data) != 1 || result.Data[0]["status"] != "terminated" {
		t.Fatalf("unexpected list result: %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestPartnerMarkContactedUsesAdminIDAndReturnsNotFound(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("create sqlmock: %v", err)
		}
		defer db.Close()
		handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})
		contactedAt := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC)
		mock.ExpectQuery("UPDATE partner_applications").WithArgs("44", int64(7)).
			WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
				int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
				"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
				nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
				"pending", contactedAt, contactedAt, int64(7), nil, nil, nil, nil,
			))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/44/contacted", ""))
		if response.Code != http.StatusOK {
			t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("database expectations: %v", err)
		}
	})

	t.Run("missing application", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatalf("create sqlmock: %v", err)
		}
		defer db.Close()
		handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})
		mock.ExpectQuery("UPDATE partner_applications").WithArgs("999", int64(7)).
			WillReturnRows(sqlmock.NewRows(partnerColumns))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/999/contacted", ""))
		if response.Code != http.StatusNotFound {
			t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusNotFound, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("database expectations: %v", err)
		}
	})
}

func TestPartnerStatusValidatesStateAndRequiresContactBeforeApproval(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newPartnerTestHandler(t, db, &capturedPartnerEmailSender{})

	for _, testCase := range []struct {
		body string
		want int
	}{
		{`{}`, http.StatusBadRequest},
		{`{"status":"unknown"}`, http.StatusBadRequest},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/44/status", testCase.body))
		if response.Code != testCase.want {
			t.Errorf("body %s: got status %d, want %d", testCase.body, response.Code, testCase.want)
		}
	}

	contactedAt := time.Now()
	mock.ExpectQuery("SELECT \\* FROM partner_applications WHERE id = \\$1").WithArgs("44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"pending", time.Now(), contactedAt, int64(7), nil, nil, nil, nil,
		))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/44/status", `{"status":"termination_notice"}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("termination notice without reason returned %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
	}

	mock.ExpectQuery("SELECT \\* FROM partner_applications WHERE id = \\$1").WithArgs("44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"pending", time.Now(), nil, nil, nil, nil, nil, nil,
		))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/44/status", `{"status":"approved"}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("approval before contact returned %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestPartnerStatusUpdateSchedulesEmailAfterSuccessfulUpdate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	sender := &capturedPartnerEmailSender{emails: make(chan auth.Email, 1)}
	handler := newPartnerTestHandler(t, db, sender)

	contactedAt := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT \\* FROM partner_applications WHERE id = \\$1").WithArgs("44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"pending", time.Now(), contactedAt, int64(7), nil, nil, nil, nil,
		))
	mock.ExpectQuery("UPDATE partner_applications").WithArgs("approved", "44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"approved", time.Now(), contactedAt, int64(7), nil, nil, nil, nil,
		))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, partnerAdminRequestWithToken(t, http.MethodPut, "/api/partners/applications/44/status", `{"status":"approved"}`))
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	select {
	case email := <-sender.emails:
		if email.To != "amina@example.test" || email.Subject != "Partnership Approved - Example Org" {
			t.Fatalf("unexpected status email: %+v", email)
		}
	case <-time.After(time.Second):
		t.Fatal("status update did not attempt the confirmation email")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestPartnerTerminationNoticeRequiresContactAndSchedulesNotice(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	sender := &capturedPartnerEmailSender{emails: make(chan auth.Email, 1)}
	handler := newPartnerTestHandler(t, db, sender)

	now := time.Now()
	deadline := now.Add(14 * 24 * time.Hour)
	mock.ExpectQuery("SELECT \\* FROM partner_applications WHERE id = \\$1").WithArgs("44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"approved", now, now, int64(7), nil, nil, nil, nil,
		))
	mock.ExpectQuery("UPDATE partner_applications").WithArgs("termination_notice", "Policy update", "44").
		WillReturnRows(sqlmock.NewRows(partnerColumns).AddRow(
			int64(44), "reseller", "gold", "Example Org", nil, nil, nil, nil, nil,
			"Amina", nil, "amina@example.test", "555-0101", nil, "KE", "Nairobi", nil,
			nil, []byte(`[]`), []byte(`[]`), nil, nil, []byte(`[]`), nil, nil, nil, nil,
			"termination_notice", now, now, int64(7), "Policy update", now, deadline, nil,
		))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, partnerAdminRequestWithToken(
		t,
		http.MethodPut,
		"/api/partners/applications/44/status",
		`{"status":"termination_notice","terminationReason":"Policy update"}`,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	select {
	case email := <-sender.emails:
		if email.Subject != "Termination Notice - Partnership with Example Org" {
			t.Fatalf("unexpected termination email subject: %q", email.Subject)
		}
		if !bytes.Contains([]byte(email.HTML), []byte("Policy update")) {
			t.Fatalf("termination reason absent from email: %s", email.HTML)
		}
	case <-time.After(time.Second):
		t.Fatal("termination notice did not schedule an email")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
