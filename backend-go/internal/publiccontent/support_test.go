package publiccontent

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

type supportRecordingEmailSender struct {
	mu     sync.Mutex
	emails []auth.Email
}

func (sender *supportRecordingEmailSender) Send(_ context.Context, email auth.Email) error {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	sender.emails = append(sender.emails, email)
	return nil
}

func (sender *supportRecordingEmailSender) count() int {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	return len(sender.emails)
}

func newContentTest(t *testing.T) (*Service, *sql.DB, sqlmock.Sqlmock, *supportRecordingEmailSender) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	mail := &supportRecordingEmailSender{}
	service, err := NewService(db, mail)
	if err != nil {
		t.Fatal(err)
	}
	return service, db, mock, mail
}

func newContentMux(t *testing.T, service *Service, db *sql.DB) (*http.ServeMux, string) {
	t.Helper()
	admin, err := auth.NewService(db, config.Config{
		JWTSecret:        "test-access-secret",
		JWTRefreshSecret: "test-refresh-secret",
		JWTExpires:       "2h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.verifyAdmin = admin.VerifyAdmin
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id": 1, "email": "admin@example.test", "is_admin": true,
	}).SignedString([]byte("test-access-secret"))
	if err != nil {
		t.Fatal(err)
	}
	return mux, token
}

func TestRegisterRoutesCoversMountedSupportContracts(t *testing.T) {
	service, db, _, _ := newContentTest(t)
	mux, _ := newContentMux(t, service, db)

	routes := []struct {
		method  string
		path    string
		pattern string
	}{
		{http.MethodGet, "/api/faqs", "GET /api/faqs"},
		{http.MethodPost, "/api/faqs", "POST /api/faqs"},
		{http.MethodDelete, "/api/faqs/17", "DELETE /api/faqs/{id}"},
		{http.MethodPost, "/api/support/contact", "POST /api/support/contact"},
		{http.MethodGet, "/api/support/messages", "GET /api/support/messages"},
		{http.MethodPatch, "/api/support/messages/17/status", "PATCH /api/support/messages/{id}/status"},
		{http.MethodPost, "/api/reports", "POST /api/reports"},
		{http.MethodGet, "/api/reports", "GET /api/reports"},
		{http.MethodPut, "/api/reports/17/resolve", "PUT /api/reports/{id}/resolve"},
		{http.MethodPost, "/api/reviews", "POST /api/reviews"},
		{http.MethodGet, "/api/reviews/stats", "GET /api/reviews/stats"},
		{http.MethodGet, "/api/reviews/rating-status?email=person%40example.test", "GET /api/reviews/rating-status"},
		{http.MethodGet, "/api/reviews/admin/list", "GET /api/reviews/admin/list"},
		{http.MethodPatch, "/api/reviews/admin/17/status", "PATCH /api/reviews/admin/{id}/status"},
	}

	for _, route := range routes {
		request := httptest.NewRequest(route.method, route.path, nil)
		_, pattern := mux.Handler(request)
		if pattern != route.pattern {
			t.Errorf("%s %s matched %q; want %q", route.method, route.path, pattern, route.pattern)
		}
	}
}

func TestFAQListAndCreateContracts(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, adminToken := newContentMux(t, service, db)

	mock.ExpectQuery(`SELECT \* FROM faqs ORDER BY order_index ASC, created_at DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "question", "answer", "category", "order_index", "created_at", "updated_at"}).
			AddRow(3, "How?", "Like this.", "Orders", 0, nil, nil))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/faqs", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"question":"How?"`) {
		t.Fatalf("GET /api/faqs = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`INSERT INTO faqs \(question, answer, category, order_index\) VALUES \(\$1,\$2,\$3,\$4\) RETURNING id`).
		WithArgs("Where?", "Here.", nil, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	response = httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/faqs", strings.NewReader(`{"question":"Where?","answer":"Here."}`))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || strings.TrimSpace(response.Body.String()) != `{"id":9}` {
		t.Fatalf("POST /api/faqs = %d %s", response.Code, response.Body.String())
	}
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM faqs WHERE id = $1`)).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodDelete, "/api/faqs/3", nil)
	request.Header.Set("Authorization", "Bearer "+adminToken)
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"message":"Deleted"}` {
		t.Fatalf("DELETE /api/faqs/3 = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFAQCreateValidationAndAdminGuard(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, adminToken := newContentMux(t, service, db)

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/faqs", strings.NewReader(`{"question":"missing answer"}`))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "question and answer required") {
		t.Fatalf("invalid FAQ response = %d %s", response.Code, response.Body.String())
	}

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/faqs"},
		{http.MethodDelete, "/api/faqs/3"},
		{http.MethodGet, "/api/support/messages"},
		{http.MethodPatch, "/api/support/messages/3/status"},
		{http.MethodGet, "/api/reports"},
		{http.MethodPut, "/api/reports/3/resolve"},
		{http.MethodGet, "/api/reviews/admin/list"},
		{http.MethodPatch, "/api/reviews/admin/3/status"},
	} {
		response = httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without admin token = %d; want 401", route.method, route.path, response.Code)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReportSubmissionUsesMountedSupportIssueFlow(t *testing.T) {
	service, db, mock, mail := newContentTest(t)
	mux, _ := newContentMux(t, service, db)

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM reported_issues WHERE reporter_email = \$1 AND created_at > \$2`).
		WithArgs("buyer@example.test", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT id FROM reported_issues WHERE reporter_email = \$1 AND issue_category_id = \$2 AND status = 'open'`).
		WithArgs("buyer@example.test", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`INSERT INTO reported_issues`).
		WithArgs("Buyer", "buyer@example.test", "555-0100", 2, "Payment Issue", "Payment failed", "/checkout").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))

	response := httptest.NewRecorder()
	body := `{"reporter_name":"Buyer","reporter_email":"BUYER@EXAMPLE.TEST","reporter_phone":"555-0100","issue_category_id":"2","description":"Payment failed","url":"/checkout"}`
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/reports", strings.NewReader(body)))
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusCreated || result["success"] != true || result["id"] != float64(42) {
		t.Fatalf("POST /api/reports = %d %s; sql expectations: %v", response.Code, response.Body.String(), mock.ExpectationsWereMet())
	}
	if mail.count() != 1 {
		t.Fatalf("support receipt emails sent = %d; want 1", mail.count())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReportDuplicateAndValidationContracts(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, _ := newContentMux(t, service, db)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/reports", strings.NewReader(`{"description":"Help","issue_category_id":2}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("missing email/category response = %d: %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM reported_issues WHERE reporter_email = \$1 AND created_at > \$2`).
		WithArgs("buyer@example.test", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT id FROM reported_issues WHERE reporter_email = \$1 AND issue_category_id = \$2 AND status = 'open'`).
		WithArgs("buyer@example.test", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(6))

	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/reports", strings.NewReader(`{"reporter_email":"buyer@example.test","description":"Help","issue_category_id":2}`)))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "already have an open report") {
		t.Fatalf("duplicate report response = %d: %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminSupportResolutionPersistsAndNotifies(t *testing.T) {
	service, db, mock, mail := newContentTest(t)
	mux, adminToken := newContentMux(t, service, db)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT reporter_email, reporter_name, issue_title FROM reported_issues WHERE id = $1`)).
		WithArgs("17").
		WillReturnRows(sqlmock.NewRows([]string{"reporter_email", "reporter_name", "issue_title"}).
			AddRow("buyer@example.test", "Buyer", "Payment Issue"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE reported_issues SET status = 'resolved', resolution_message = $1, updated_at = NOW() WHERE id = $2`)).
		WithArgs("Refund issued", "17").
		WillReturnResult(sqlmock.NewResult(0, 1))

	request := httptest.NewRequest(http.MethodPut, "/api/reports/17/resolve", strings.NewReader(`{"resolution_message":"Refund issued"}`))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Issue marked as resolved") {
		t.Fatalf("PUT /api/reports/17/resolve = %d %s", response.Code, response.Body.String())
	}
	if mail.count() != 1 {
		t.Fatalf("resolution notifications = %d; want 1", mail.count())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminSupportMessagesFilterContract(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, adminToken := newContentMux(t, service, db)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM reported_issues WHERE status = $1 AND issue_category_id = $2 ORDER BY created_at DESC`)).
		WithArgs("open", "2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "issue_category_id"}).AddRow(12, "open", 2))

	request := httptest.NewRequest(http.MethodGet, "/api/support/messages?status=open&category=2", nil)
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"issue_category_id":2`) {
		t.Fatalf("GET /api/support/messages = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewPublicStatsAndRatingStatusContracts(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, _ := newContentMux(t, service, db)

	mock.ExpectQuery(`WITH first_email_ratings AS`).
		WillReturnRows(sqlmock.NewRows([]string{"average_rating", "total_reviews"}).AddRow(nil, int64(0)))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/reviews/stats", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"average_rating":0`) ||
		!strings.Contains(response.Body.String(), `"total_reviews":0`) {
		t.Fatalf("GET /api/reviews/stats = %d %s", response.Code, response.Body.String())
	}
}

func TestReviewSubmissionPreservesFirstRatingAndNotifies(t *testing.T) {
	service, db, mock, mail := newContentTest(t)
	service.adminEmail = "fallback@example.test"
	mux, _ := newContentMux(t, service, db)
	mock.ExpectQuery(`SELECT rating\s+FROM store_reviews`).
		WithArgs("buyer@example.test").
		WillReturnRows(sqlmock.NewRows([]string{"rating"}))
	mock.ExpectQuery(`INSERT INTO store_reviews \(`).
		WithArgs("Buyer", "buyer@example.test", "Checkout", false, "Great store", 5).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(15))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT email FROM users WHERE is_admin = true AND email IS NOT NULL`)).
		WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("admin@example.test"))

	body := `{"reviewer_name":" Buyer ","reviewer_email":" BUYER@EXAMPLE.TEST ","feedback_changes":"Checkout","would_recommend":false,"general_thoughts":"Great store","rating":5}`
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(body)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"rating_recorded":true`) ||
		!strings.Contains(response.Body.String(), `"id":15`) {
		t.Fatalf("POST /api/reviews = %d %s", response.Code, response.Body.String())
	}
	deadline := time.Now().Add(time.Second)
	for mail.count() != 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if mail.count() != 3 {
		t.Fatalf("review notification emails = %d; want DB admin, configured admin, and reviewer notifications", mail.count())
	}
	mail.mu.Lock()
	recipients := []string{mail.emails[0].To, mail.emails[1].To, mail.emails[2].To}
	mail.mu.Unlock()
	if !reflect.DeepEqual(recipients, []string{"admin@example.test", "fallback@example.test", "buyer@example.test"}) {
		t.Fatalf("review notification recipients = %v", recipients)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewSecondSubmissionKeepsOriginalRatingAndValidatesModeration(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, adminToken := newContentMux(t, service, db)
	mock.ExpectQuery(`SELECT rating\s+FROM store_reviews`).
		WithArgs("buyer@example.test").
		WillReturnRows(sqlmock.NewRows([]string{"rating"}).AddRow(int64(4)))
	mock.ExpectQuery(`INSERT INTO store_reviews \(`).
		WithArgs("Buyer", "buyer@example.test", "Checkout", true, "Another note", nil).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(16))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT email FROM users WHERE is_admin = true AND email IS NOT NULL`)).
		WillReturnRows(sqlmock.NewRows([]string{"email"}))

	body := `{"reviewer_name":"Buyer","reviewer_email":"buyer@example.test","feedback_changes":"Checkout","would_recommend":true,"general_thoughts":"Another note","rating":2}`
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/reviews", strings.NewReader(body)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"rating_recorded":false`) ||
		!strings.Contains(response.Body.String(), "original rating") {
		t.Fatalf("second review response = %d %s", response.Code, response.Body.String())
	}

	request := httptest.NewRequest(http.MethodPatch, "/api/reviews/admin/16/status", strings.NewReader(`{"status":"invalid"}`))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Invalid status.") {
		t.Fatalf("invalid review moderation response = %d %s", response.Code, response.Body.String())
	}
	mock.ExpectQuery(`SELECT\s+sr\.\*`).
		WithArgs("approved").
		WillReturnRows(sqlmock.NewRows([]string{"id", "reviewer_email", "display_rating"}).
			AddRow(16, "buyer@example.test", 4))
	request = httptest.NewRequest(http.MethodGet, "/api/reviews/admin/list?status=approved", nil)
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"display_rating":4`) {
		t.Fatalf("GET /api/reviews/admin/list = %d %s", response.Code, response.Body.String())
	}
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE store_reviews SET status = $1, updated_at = NOW() WHERE id = $2 RETURNING id`)).
		WithArgs("approved", "16").
		WillReturnResult(sqlmock.NewResult(0, 1))
	request = httptest.NewRequest(http.MethodPatch, "/api/reviews/admin/16/status", strings.NewReader(`{"status":"approved"}`))
	request.Header.Set("Authorization", "Bearer "+adminToken)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Review status updated successfully") {
		t.Fatalf("PATCH /api/reviews/admin/16/status = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewRatingStatusContracts(t *testing.T) {
	service, db, mock, _ := newContentTest(t)
	mux, _ := newContentMux(t, service, db)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/reviews/rating-status", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("missing rating email response = %d: %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT rating\s+FROM store_reviews`).
		WithArgs("buyer@example.test").
		WillReturnRows(sqlmock.NewRows([]string{"rating"}).AddRow(int64(4)))
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/reviews/rating-status?email=%20BUYER%40EXAMPLE.TEST%20", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"has_rating":true`) ||
		!strings.Contains(response.Body.String(), `"rating":4`) {
		t.Fatalf("GET /api/reviews/rating-status = %d %s", response.Code, response.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
