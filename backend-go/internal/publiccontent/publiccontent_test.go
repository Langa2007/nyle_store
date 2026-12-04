package publiccontent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

type testEmailSender struct {
	err error
}

func (sender testEmailSender) Send(_ context.Context, _ auth.Email) error {
	return sender.err
}

type newsletterRecordingSender struct {
	emails []auth.Email
}

func (sender *newsletterRecordingSender) Send(_ context.Context, email auth.Email) error {
	sender.emails = append(sender.emails, email)
	return nil
}

func newTestService(t *testing.T, sender EmailSender) (*Service, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	service, err := NewService(db, sender)
	if err != nil {
		t.Fatal(err)
	}
	service.wait = func(context.Context, time.Duration) error { return nil }
	return service, db, mock
}

func passThrough(next http.Handler) http.Handler { return next }

func TestRegisterRoutesCoversNewsletterAndPublicHero(t *testing.T) {
	service, _, _ := newTestService(t, nil)
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)

	for _, route := range []struct {
		method  string
		path    string
		pattern string
	}{
		{http.MethodPost, "/api/newsletter/subscribe", "POST /api/newsletter/subscribe"},
		{http.MethodGet, "/api/newsletter/subscribers", "GET /api/newsletter/subscribers"},
		{http.MethodPost, "/api/newsletter/send", "POST /api/newsletter/send"},
		{http.MethodGet, "/api/hero/active", "GET /api/hero/active"},
	} {
		request := httptest.NewRequest(route.method, route.path, nil)
		_, pattern := mux.Handler(request)
		if pattern != route.pattern {
			t.Errorf("%s %s matched %q; want %q", route.method, route.path, pattern, route.pattern)
		}
	}
}

func TestEnsureSchemaSeedsDefaultHeroSlidesOnlyWhenEmpty(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, table := range []string{"newsletter_subscribers", "announcements", "activity_logs", "hero_slides"} {
		mock.ExpectExec("CREATE TABLE IF NOT EXISTS " + table).
			WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*)::int FROM hero_slides`)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	for range defaultHeroSlides {
		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO hero_slides
			(title, subtitle, image_url, button_text, button_link, order_index, is_active)
			VALUES ($1, $2, $3, $4, $5, $6, true)`)).
			WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	if err := EnsureSchema(context.Background(), db); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribeValidationAndDuplicateContract(t *testing.T) {
	service, _, mock := newTestService(t, nil)
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)

	for _, body := range []string{`{}`, `{"email":"invalid"}`} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/newsletter/subscribe", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid subscription status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
	}

	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO newsletter_subscribers (email) VALUES ($1) ON CONFLICT (email) DO NOTHING`)).
		WithArgs("shopper@example.com").WillReturnResult(sqlmock.NewResult(0, 0))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/newsletter/subscribe", strings.NewReader(`{"email":"shopper@example.com"}`)))
	if response.Code != http.StatusOK {
		t.Fatalf("duplicate subscription status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["alreadySubscribed"] != true {
		t.Fatalf("alreadySubscribed = %v, want true", result["alreadySubscribed"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublicHeroActiveReturnsOrderedSlides(t *testing.T) {
	service, _, mock := newTestService(t, nil)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM hero_slides WHERE is_active = true ORDER BY order_index ASC, created_at DESC`)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "is_active"}).AddRow(3, "Featured", true))

	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/hero/active", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/hero/active status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var slides []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &slides); err != nil {
		t.Fatal(err)
	}
	if len(slides) != 1 || slides[0]["title"] != "Featured" {
		t.Fatalf("unexpected slide response: %s", response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribersListReturnsPersistedRows(t *testing.T) {
	service, _, mock := newTestService(t, nil)
	service.verifyAdmin = passThrough
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM newsletter_subscribers ORDER BY subscribed_at DESC`)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "email"}).AddRow(5, "buyer@example.com"))
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/newsletter/subscribers", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "buyer@example.com") {
		t.Fatalf("GET /api/newsletter/subscribers = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPublicHeroRouteIsMountedAndNewsletterAdminRouteIsProtected(t *testing.T) {
	service, db, mock := newTestService(t, nil)
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        "public-content-test-key",
		JWTRefreshSecret: "public-content-refresh-key",
		JWTExpires:       "2h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.verifyAdmin = authService.VerifyAdmin
	handler := platform.NewHandler(config.Config{}, authService, service)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM hero_slides WHERE is_active = true ORDER BY order_index ASC, created_at DESC`)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title"}).AddRow(3, "Featured"))
	hero := httptest.NewRecorder()
	handler.ServeHTTP(hero, httptest.NewRequest(http.MethodGet, "/api/hero/active", nil))
	if hero.Code != http.StatusOK || !strings.Contains(hero.Body.String(), "Featured") {
		t.Fatalf("mounted hero route = %d %s", hero.Code, hero.Body.String())
	}

	adminRoute := httptest.NewRecorder()
	handler.ServeHTTP(adminRoute, httptest.NewRequest(http.MethodGet, "/api/newsletter/subscribers", nil))
	if adminRoute.Code != http.StatusUnauthorized {
		t.Fatalf("newsletter subscriber route without credentials = %d, want 401", adminRoute.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSendAnnouncementPersistsNoSubscriberResponse(t *testing.T) {
	service, _, mock := newTestService(t, testEmailSender{})
	service.verifyAdmin = passThrough
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO announcements (title, message) VALUES ($1, $2)`)).
		WithArgs("Notice", "Store update").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO activity_logs (admin_id, action, target) VALUES ($1, $2, $3)`)).
		WithArgs(nil, "Sent Newsletter", "newsletter").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT email FROM newsletter_subscribers`)).
		WillReturnRows(sqlmock.NewRows([]string{"email"}))

	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/newsletter/send", strings.NewReader(`{"title":"Notice","message":"Store update"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "No subscribers to send to.") {
		t.Fatalf("POST /api/newsletter/send = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSendAnnouncementReportsProviderFailure(t *testing.T) {
	service, _, mock := newTestService(t, testEmailSender{err: errors.New("provider unavailable")})
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO announcements (title, message) VALUES ($1, $2)`)).
		WithArgs("Notice", "Store update").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO activity_logs (admin_id, action, target) VALUES ($1, $2, $3)`)).
		WithArgs(nil, "Sent Newsletter", "newsletter").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT email FROM newsletter_subscribers`)).
		WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("subscriber@example.com"))

	response := httptest.NewRecorder()
	service.sendAnnouncement(response, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"title":"Notice","message":"Store update"}`)))
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "All emails failed to send.") {
		t.Fatalf("all-failed announcement response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSendAnnouncementDeliversToEverySubscriber(t *testing.T) {
	sender := &newsletterRecordingSender{}
	service, _, mock := newTestService(t, sender)
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO announcements (title, message) VALUES ($1, $2)`)).
		WithArgs("Notice", "Store update").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO activity_logs (admin_id, action, target) VALUES ($1, $2, $3)`)).
		WithArgs(nil, "Sent Newsletter", "newsletter").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT email FROM newsletter_subscribers`)).
		WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("a@example.com").AddRow("b@example.com"))

	response := httptest.NewRecorder()
	service.sendAnnouncement(response, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"title":"Notice","message":"Store update"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"sent":2`) {
		t.Fatalf("announcement response = %d %s", response.Code, response.Body.String())
	}
	if len(sender.emails) != 2 || sender.emails[0].Subject != "Notice" ||
		!strings.Contains(sender.emails[1].HTML, "Store update") {
		t.Fatalf("unexpected email delivery side effects: %+v", sender.emails)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
