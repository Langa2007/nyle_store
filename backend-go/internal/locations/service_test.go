package locations

import (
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
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

const (
	testJWTSecret = "location-test-signing-key"
	testUserID    = int64(42)
)

func TestMountedLocationRouteContracts(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()

	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        testJWTSecret,
		JWTRefreshSecret: "location-test-refresh-key",
		JWTExpires:       "2h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	locationService, err := NewService(db, authService.LocationAuth)
	if err != nil {
		t.Fatalf("create location service: %v", err)
	}
	handler := platform.NewHandler(config.Config{}, authService, locationService)

	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/api/location", body: `{"address":"1 Main St"}`},
		{method: http.MethodGet, path: "/api/location"},
		{method: http.MethodDelete, path: "/api/location/9"},
	} {
		response := serve(handler, request.method, request.path, request.body, "")
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without credentials status = %d, want %d", request.method, request.path, response.Code, http.StatusUnauthorized)
		}
	}

	token := signedUserToken(t)
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE user_locations SET is_default = false WHERE user_id = \$1`).
		WithArgs(testUserID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO user_locations \(user_id, name, address, latitude, longitude, is_default\)`).
		WithArgs(testUserID, "Home", "1 Main St", "1.25", nil, true).
		WillReturnRows(locationRows().AddRow(
			int64(9), testUserID, "Home", "1 Main St", "1.25000000", nil, true,
			time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
		))
	mock.ExpectCommit()

	saved := serve(handler, http.MethodPost, "/api/location", `{"name":"Home","address":"1 Main St","latitude":1.25,"is_default":true}`, token)
	if saved.Code != http.StatusCreated {
		t.Fatalf("POST /api/location status = %d, want %d; body=%s", saved.Code, http.StatusCreated, saved.Body.String())
	}
	var saveResponse struct {
		Message  string   `json:"message"`
		Location Location `json:"location"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &saveResponse); err != nil {
		t.Fatalf("decode save response: %v", err)
	}
	if saveResponse.Message != "Location saved successfully" ||
		saveResponse.Location.ID != 9 ||
		saveResponse.Location.UserID != float64(testUserID) ||
		saveResponse.Location.Name == nil || *saveResponse.Location.Name != "Home" ||
		saveResponse.Location.Latitude == nil || *saveResponse.Location.Latitude != "1.25000000" {
		t.Fatalf("unexpected save response: %+v", saveResponse)
	}

	mock.ExpectQuery(`SELECT id, user_id, name, address, latitude::text, longitude::text, is_default, created_at, updated_at FROM user_locations WHERE user_id = \$1 ORDER BY is_default DESC, updated_at DESC`).
		WithArgs(testUserID).
		WillReturnRows(locationRows().AddRow(
			int64(9), testUserID, "Home", "1 Main St", "1.25000000", nil, true,
			time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
		))
	listed := serve(handler, http.MethodGet, "/api/location?user_id=999", "", token)
	if listed.Code != http.StatusOK {
		t.Fatalf("GET /api/location status = %d, want %d; body=%s", listed.Code, http.StatusOK, listed.Body.String())
	}
	var listResponse struct {
		Locations []Location `json:"locations"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &listResponse); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResponse.Locations) != 1 || listResponse.Locations[0].ID != 9 {
		t.Fatalf("unexpected list response: %+v", listResponse)
	}

	mock.ExpectQuery(`SELECT id, user_id, name, address, latitude::text, longitude::text, is_default, created_at, updated_at FROM user_locations WHERE user_id = \$1 ORDER BY is_default DESC, updated_at DESC`).
		WithArgs(testUserID).
		WillReturnRows(locationRows())
	cookieListed := serveWithCookie(handler, http.MethodGet, "/api/location", "adminAccessToken", token)
	if cookieListed.Code != http.StatusOK {
		t.Fatalf("GET /api/location with legacy auth cookie status = %d, want %d; body=%s", cookieListed.Code, http.StatusOK, cookieListed.Body.String())
	}

	mock.ExpectQuery(`DELETE FROM user_locations WHERE id = \$1 AND user_id = \$2 RETURNING id`).
		WithArgs("9", testUserID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(9)))
	deletedOwned := serve(handler, http.MethodDelete, "/api/location/9", "", token)
	if deletedOwned.Code != http.StatusOK {
		t.Fatalf("DELETE /api/location/9 for owner status = %d, want %d; body=%s", deletedOwned.Code, http.StatusOK, deletedOwned.Body.String())
	}

	mock.ExpectQuery(`DELETE FROM user_locations WHERE id = \$1 AND user_id = \$2 RETURNING id`).
		WithArgs("10", testUserID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	deleted := serve(handler, http.MethodDelete, "/api/location/10", "", token)
	if deleted.Code != http.StatusNotFound {
		t.Fatalf("DELETE /api/location/10 status = %d, want %d; body=%s", deleted.Code, http.StatusNotFound, deleted.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}

func TestSaveLocationRequiresAddress(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        testJWTSecret,
		JWTRefreshSecret: "location-test-refresh-key",
		JWTExpires:       "2h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	locationService, err := NewService(db, authService.LocationAuth)
	if err != nil {
		t.Fatalf("create location service: %v", err)
	}
	handler := platform.NewHandler(config.Config{}, authService, locationService)

	response := serve(handler, http.MethodPost, "/api/location", `{}`, signedUserToken(t))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Address is required") {
		t.Fatalf("missing address response = %d %s", response.Code, response.Body.String())
	}
}

func serve(handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func serveWithCookie(handler http.Handler, method, path, name, value string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.AddCookie(&http.Cookie{Name: name, Value: value})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func signedUserToken(t *testing.T) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id":    testUserID,
		"email": "customer@example.test",
		"role":  "user",
	})
	signed, err := token.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("sign test token: %v", err)
	}
	return signed
}

func locationRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "user_id", "name", "address", "latitude", "longitude", "is_default", "created_at", "updated_at",
	})
}
