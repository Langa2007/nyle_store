package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

func TestCookiePreferencesBodyUserIDContract(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()

	service, err := NewService(db, config.Config{
		JWTSecret:        "cookie-preferences-test-secret",
		JWTRefreshSecret: "cookie-preferences-test-refresh",
		JWTExpires:       "2h",
	}, Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)

	mock.ExpectExec(`UPDATE users SET cookie_preferences = \$1 WHERE id = \$2`).
		WithArgs(sqlmock.AnyArg(), int64(17)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	request := httptest.NewRequest(http.MethodPost, "/api/user/cookie-preferences",
		strings.NewReader(`{"user_id":17,"preferences":{"analytics":true}}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"success":true`) {
		t.Fatalf("cookie preference response = %d %s", response.Code, response.Body.String())
	}

	missing := httptest.NewRequest(http.MethodPost, "/api/user/cookie-preferences",
		strings.NewReader(`{"preferences":{"analytics":false}}`))
	missingResponse := httptest.NewRecorder()
	mux.ServeHTTP(missingResponse, missing)
	if missingResponse.Code != http.StatusUnauthorized ||
		!strings.Contains(missingResponse.Body.String(), "Authentication required") {
		t.Fatalf("missing user id response = %d %s", missingResponse.Code, missingResponse.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}
