package auth

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"golang.org/x/crypto/bcrypt"
)

type bcryptHashMatcher struct{}

func (bcryptHashMatcher) Match(value driver.Value) bool {
	hash, ok := value.(string)
	return ok && strings.HasPrefix(hash, "$2")
}

func newGoogleAuthHarness(
	t *testing.T,
	clientID string,
	status int,
	body string,
) (*sql.DB, sqlmock.Sqlmock, *httptest.Server, http.Handler) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tokeninfo" {
			t.Errorf("provider path = %q, want /tokeninfo", r.URL.Path)
		}
		if r.URL.Query().Get("id_token") != "google-id-token" {
			t.Errorf("provider token query = %q, want submitted ID token", r.URL.Query().Get("id_token"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(provider.Close)

	service, err := NewService(db, config.Config{
		JWTSecret:        "google-access-test-secret",
		JWTRefreshSecret: "google-refresh-test-secret",
		JWTExpires:       "2h",
		GoogleClientID:   clientID,
	}, Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	service.googleHTTPClient = provider.Client()
	service.googleTokenInfoURL = provider.URL + "/tokeninfo"
	service.now = func() time.Time { return time.Unix(2_000_000_000, 0) }
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return db, mock, provider, mux
}

func googleTokenInfo(exp string, verified string, audience string) string {
	return fmt.Sprintf(
		`{"sub":"google-subject","aud":%q,"email":"Google.User@Example.test","name":"Google User","email_verified":%s,"exp":%s}`,
		audience, verified, exp,
	)
}

func googleRequest(handler http.Handler, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/auth/google", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestGoogleLoginVerifiesIdentityPersistsUserAndSetsAccessCookie(t *testing.T) {
	exp := int64(2_000_000_100)
	db, mock, _, handler := newGoogleAuthHarness(
		t,
		"google-client",
		http.StatusOK,
		googleTokenInfo(fmt.Sprint(exp), "true", "google-client"),
	)
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO users (name, email, password)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (email) DO UPDATE
		 SET name = COALESCE(NULLIF(users.name, ''), EXCLUDED.name)
		 RETURNING id, name, email, password`)).
		WithArgs("Google User", "google.user@example.test", bcryptHashMatcher{}).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "password"}).
			AddRow(42, "Google User", "google.user@example.test", "$2a$10$test"))

	response := googleRequest(handler, `{"id_token":"google-id-token"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body)
	}
	var result struct {
		User struct {
			ID    int64  `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.User.ID != 42 || result.User.Email != "google.user@example.test" {
		t.Fatalf("user response = %+v", result.User)
	}

	var accessCookie *http.Cookie
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == "token" {
			accessCookie = cookie
			break
		}
	}
	if accessCookie == nil || !accessCookie.HttpOnly || !accessCookie.Secure {
		t.Fatal("Google login must set a Secure, HttpOnly access cookie")
	}
	claims, err := parseToken(accessCookie.Value, "google-access-test-secret")
	if err != nil || claims["id"] != float64(42) || claims["email"] != "google.user@example.test" {
		t.Fatalf("issued access token claims = %v, error = %v", claims, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
	_ = db
}

func TestGoogleLoginRejectsInvalidUnverifiedExpiredAndWrongAudienceTokens(t *testing.T) {
	expired := int64(1_999_999_999)
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "provider rejects token", status: http.StatusUnauthorized, body: `{}`},
		{name: "wrong audience", status: http.StatusOK, body: googleTokenInfo(`2000000100`, "true", "other-client")},
		{name: "email not verified", status: http.StatusOK, body: googleTokenInfo(`2000000100`, "false", "google-client")},
		{name: "expired token", status: http.StatusOK, body: googleTokenInfo(fmt.Sprint(expired), "true", "google-client")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, mock, _, handler := newGoogleAuthHarness(t, "google-client", test.status, test.body)
			response := googleRequest(handler, `{"id_token":"google-id-token"}`)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body=%s", response.Code, response.Body)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("unexpected database call: %v", err)
			}
		})
	}
}

func TestGoogleLoginRejectsMissingTokenAndReportsMissingConfiguration(t *testing.T) {
	_, mock, _, handler := newGoogleAuthHarness(t, "google-client", http.StatusOK, `{}`)
	if response := googleRequest(handler, `{}`); response.Code != http.StatusBadRequest {
		t.Fatalf("missing-token status = %d, want 400; body=%s", response.Code, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database call: %v", err)
	}

	_, mock, _, unconfigured := newGoogleAuthHarness(t, "", http.StatusOK, `{}`)
	if response := googleRequest(unconfigured, `{"id_token":"google-id-token"}`); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured status = %d, want 503; body=%s", response.Code, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unconfigured handler made database call: %v", err)
	}
}

func TestGoogleEmailVerificationAcceptsGoogleBooleanEncodings(t *testing.T) {
	if !googleEmailVerified(json.RawMessage(`true`)) ||
		!googleEmailVerified(json.RawMessage(`"true"`)) ||
		googleEmailVerified(json.RawMessage(`false`)) ||
		googleEmailVerified(nil) {
		t.Fatal("Google email verification accepted or rejected an unexpected value")
	}
	if got := googleTokenIsCurrent(json.RawMessage(`"2000000100"`), time.Unix(2_000_000_000, 0)); !got {
		t.Fatal("quoted Google expiration was rejected")
	}
	if got := googleTokenIsCurrent(json.RawMessage(`1999999999`), time.Unix(2_000_000_000, 0)); got {
		t.Fatal("expired numeric Google expiration was accepted")
	}
}

func TestGoogleLoginStoresUnusablePasswordHash(t *testing.T) {
	hash, err := randomGooglePasswordHash()
	if err != nil {
		t.Fatalf("generate random password hash: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte("known-password")); err == nil {
		t.Fatal("Google account password hash matches a known password")
	}
	if len(hash) == 0 {
		t.Fatal("Google account password hash is empty")
	}
}
