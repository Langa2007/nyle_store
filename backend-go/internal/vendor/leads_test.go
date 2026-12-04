package vendor

import (
	"bytes"
	"context"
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

var vendorLeadColumns = []string{
	"id", "full_name", "business_name", "email", "business_email", "phone",
	"business_phone", "location", "country", "latitude", "longitude", "type",
	"status", "created_at",
}

type capturedLeadEmailSender struct {
	emails []auth.Email
	err    error
}

func (sender *capturedLeadEmailSender) Send(_ context.Context, email auth.Email) error {
	sender.emails = append(sender.emails, email)
	return sender.err
}

func newLeadTestHandler(t *testing.T, db *sql.DB, sender auth.EmailSender) http.Handler {
	t.Helper()
	cfg := config.Config{
		JWTSecret:         "vendor-lead-test-secret",
		JWTRefreshSecret:  "vendor-lead-test-refresh-secret",
		JWTExpires:        "1h",
		ResendFromEmail:   "Nyle Test <seller@example.test>",
		SellerFrontendURL: "https://seller.example.test/",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	leadService, err := NewLeadService(db, authService.VerifyAdmin, sender, cfg.SellerFrontendURL, cfg.ResendFromEmail)
	if err != nil {
		t.Fatalf("create vendor lead service: %v", err)
	}
	return platform.NewHandler(cfg, leadService)
}

func vendorLeadAdminToken(t *testing.T, isAdmin bool) string {
	t.Helper()
	claims := jwt.MapClaims{
		"is_admin": isAdmin,
		"exp":      time.Now().Add(time.Hour).Unix(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("vendor-lead-test-secret"))
	if err != nil {
		t.Fatalf("sign admin token: %v", err)
	}
	return token
}

func withVendorLeadAdmin(t *testing.T, request *http.Request, isAdmin bool) {
	t.Helper()
	request.Header.Set("Authorization", "Bearer "+vendorLeadAdminToken(t, isAdmin))
}

func TestVendorLeadMountedAdminRoutesRequireAdministrator(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/vendor-leads"},
		{http.MethodGet, "/api/vendor-leads/"},
		{http.MethodPatch, "/api/vendor-leads/12"},
		{http.MethodPost, "/api/vendor-leads/12/send-link"},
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

func TestVendorLeadAdminRouteRejectsNonAdministrator(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	request := httptest.NewRequest(http.MethodGet, "/api/vendor-leads", nil)
	withVendorLeadAdmin(t, request, false)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database calls: %v", err)
	}
}

func TestSubmitVendorLeadRequiresEmailAndPhone(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	for _, body := range []string{`{}`, `{"email":"seller@example.test"}`, `{"phone":"555-1234"}`} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/vendor-leads/submit", bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("body %s: got status %d, want %d; response=%s", body, response.Code, http.StatusBadRequest, response.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database calls: %v", err)
	}
}

func TestSubmitVendorLeadUsesKenyanDefaultAndReturnsCreatedRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	createdAt := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO vendor_leads").
		WithArgs("Asha", "Asha Traders", "asha@example.test", nil, "555-1234", nil, nil, "kenyan").
		WillReturnRows(sqlmock.NewRows(vendorLeadColumns).
			AddRow(19, "Asha", "Asha Traders", "asha@example.test", nil, "555-1234", nil, nil, nil, nil, nil, "kenyan", "interested", createdAt))
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	request := httptest.NewRequest(http.MethodPost, "/api/vendor-leads/submit", bytes.NewBufferString(
		`{"full_name":"Asha","business_name":"Asha Traders","email":"asha@example.test","phone":"555-1234"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusCreated, response.Body.String())
	}
	var body struct {
		Message string         `json:"message"`
		Lead    map[string]any `json:"lead"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Message != "Interest captured successfully! Our team will contact you soon." ||
		body.Lead["type"] != "kenyan" || body.Lead["email"] != "asha@example.test" ||
		body.Lead["id"] != float64(19) {
		t.Fatalf("unexpected lead response: %#v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAdminCanListAndUpdateVendorLeads(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	createdAt := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT \\* FROM vendor_leads ORDER BY created_at DESC").
		WillReturnRows(sqlmock.NewRows(vendorLeadColumns).
			AddRow(19, "Asha", "Asha Traders", "asha@example.test", nil, "555-1234", nil, nil, nil, nil, nil, "kenyan", "interested", createdAt))
	mock.ExpectExec("UPDATE vendor_leads SET status = \\$1 WHERE id = \\$2").
		WithArgs("contacted", "19").WillReturnResult(sqlmock.NewResult(0, 1))
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	listRequest := httptest.NewRequest(http.MethodGet, "/api/vendor-leads", nil)
	withVendorLeadAdmin(t, listRequest, true)
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list status %d, want %d: %s", listResponse.Code, http.StatusOK, listResponse.Body.String())
	}
	var listBody map[string]json.RawMessage
	if err := json.Unmarshal(listResponse.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	var leads []map[string]any
	if err := json.Unmarshal(listBody["leads"], &leads); err != nil || len(leads) != 1 || leads[0]["email"] != "asha@example.test" {
		t.Fatalf("unexpected leads response: %#v, error=%v", leads, err)
	}

	updateRequest := httptest.NewRequest(http.MethodPatch, "/api/vendor-leads/19", bytes.NewBufferString(`{"status":"contacted"}`))
	updateRequest.Header.Set("Content-Type", "application/json")
	withVendorLeadAdmin(t, updateRequest, true)
	updateResponse := httptest.NewRecorder()
	handler.ServeHTTP(updateResponse, updateRequest)
	if updateResponse.Code != http.StatusOK || updateResponse.Body.String() != "{\"message\":\"Lead status updated\"}\n" {
		t.Fatalf("unexpected update response: %d %s", updateResponse.Code, updateResponse.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorLeadRoutesRespondThroughHTTPServer(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	createdAt := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO vendor_leads").
		WithArgs(nil, nil, "maya@example.test", nil, "555-0177", nil, nil, "kenyan").
		WillReturnRows(sqlmock.NewRows(vendorLeadColumns).
			AddRow(20, nil, nil, "maya@example.test", nil, "555-0177", nil, nil, nil, nil, nil, "kenyan", "interested", createdAt))
	mock.ExpectQuery("SELECT \\* FROM vendor_leads ORDER BY created_at DESC").
		WillReturnRows(sqlmock.NewRows(vendorLeadColumns).
			AddRow(20, nil, nil, "maya@example.test", nil, "555-0177", nil, nil, nil, nil, nil, "kenyan", "interested", createdAt))
	mock.ExpectExec("UPDATE vendor_leads SET status = \\$1 WHERE id = \\$2").
		WithArgs("contacted", "20").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT id, full_name, email, type, status FROM vendor_leads WHERE id = \\$1").
		WithArgs("20").
		WillReturnRows(sqlmock.NewRows([]string{"id", "full_name", "email", "type", "status"}).
			AddRow(20, nil, "maya@example.test", "kenyan", "contacted"))
	mock.ExpectExec("UPDATE vendor_leads SET status = 'link_sent' WHERE id = \\$1").
		WithArgs("20").WillReturnResult(sqlmock.NewResult(0, 1))
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := server.Client()

	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/vendor-leads/submit", bytes.NewBufferString(
		`{"email":"maya@example.test","phone":"555-0177"}`,
	))
	if err != nil {
		t.Fatalf("create submit request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("submit lead request: %v", err)
	}
	if response.StatusCode != http.StatusCreated {
		t.Errorf("POST /api/vendor-leads/submit returned %d, want %d", response.StatusCode, http.StatusCreated)
	}
	_ = response.Body.Close()

	probe := func(method, path, body string) int {
		t.Helper()
		request, err := http.NewRequest(method, server.URL+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("create %s %s request: %v", method, path, err)
		}
		request.Header.Set("Authorization", "Bearer "+vendorLeadAdminToken(t, true))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("%s %s request: %v", method, path, err)
		}
		defer response.Body.Close()
		return response.StatusCode
	}
	if got := probe(http.MethodGet, "/api/vendor-leads/", ""); got != http.StatusOK {
		t.Errorf("GET /api/vendor-leads/ returned %d, want %d", got, http.StatusOK)
	}
	if got := probe(http.MethodPatch, "/api/vendor-leads/20", `{"status":"contacted"}`); got != http.StatusOK {
		t.Errorf("PATCH /api/vendor-leads/20 returned %d, want %d", got, http.StatusOK)
	}
	if got := probe(http.MethodPost, "/api/vendor-leads/20/send-link", ""); got != http.StatusOK {
		t.Errorf("POST /api/vendor-leads/20/send-link returned %d, want %d", got, http.StatusOK)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestSendSignupLinkSendsEmailAndMarksContactedLead(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT id, full_name, email, type, status FROM vendor_leads WHERE id = \\$1").
		WithArgs("19").
		WillReturnRows(sqlmock.NewRows([]string{"id", "full_name", "email", "type", "status"}).
			AddRow(19, "Asha", "asha@example.test", "overseas", "contacted"))
	mock.ExpectExec("UPDATE vendor_leads SET status = 'link_sent' WHERE id = \\$1").
		WithArgs("19").WillReturnResult(sqlmock.NewResult(0, 1))
	sender := &capturedLeadEmailSender{}
	handler := newLeadTestHandler(t, db, sender)

	request := httptest.NewRequest(http.MethodPost, "/api/vendor-leads/19/send-link", nil)
	withVendorLeadAdmin(t, request, true)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	const expectedLink = "https://seller.example.test/vendor/overseas-sellers"
	if body["link"] != expectedLink || body["message"] != "Signup link sent successfully" {
		t.Fatalf("unexpected response: %#v", body)
	}
	if len(sender.emails) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.emails))
	}
	email := sender.emails[0]
	if email.From != "Nyle Test <seller@example.test>" || email.To != "asha@example.test" ||
		email.Subject != "Your Nyle seller signup link" || !bytes.Contains([]byte(email.HTML), []byte(expectedLink)) ||
		!bytes.Contains([]byte(email.HTML), []byte("Hello Asha,")) {
		t.Fatalf("unexpected signup email: %#v", email)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestSendSignupLinkRequiresContactedLeadAndDoesNotUpdateOnProviderFailure(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		status      string
		senderError error
		wantStatus  int
	}{
		{name: "not yet contacted", status: "interested", wantStatus: http.StatusBadRequest},
		{name: "provider failure", status: "contacted", senderError: errors.New("provider unavailable"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("create sqlmock: %v", err)
			}
			defer db.Close()
			mock.ExpectQuery("SELECT id, full_name, email, type, status FROM vendor_leads WHERE id = \\$1").
				WithArgs("19").
				WillReturnRows(sqlmock.NewRows([]string{"id", "full_name", "email", "type", "status"}).
					AddRow(19, nil, "asha@example.test", "kenyan", testCase.status))
			sender := &capturedLeadEmailSender{err: testCase.senderError}
			handler := newLeadTestHandler(t, db, sender)

			request := httptest.NewRequest(http.MethodPost, "/api/vendor-leads/19/send-link", nil)
			withVendorLeadAdmin(t, request, true)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.wantStatus {
				t.Fatalf("got status %d, want %d; body=%s", response.Code, testCase.wantStatus, response.Body.String())
			}
			if testCase.senderError == nil && len(sender.emails) != 0 {
				t.Fatalf("sent %d emails for uncontacted lead", len(sender.emails))
			}
			if testCase.senderError != nil && len(sender.emails) != 1 {
				t.Fatalf("sent %d emails after provider error, want attempted send", len(sender.emails))
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("database expectations: %v", err)
			}
		})
	}
}

func TestSendSignupLinkReturnsNotFoundForMissingLead(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT id, full_name, email, type, status FROM vendor_leads WHERE id = \\$1").
		WithArgs("404").WillReturnError(sql.ErrNoRows)
	handler := newLeadTestHandler(t, db, &capturedLeadEmailSender{})

	request := httptest.NewRequest(http.MethodPost, "/api/vendor-leads/404/send-link", nil)
	withVendorLeadAdmin(t, request, true)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusNotFound, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
