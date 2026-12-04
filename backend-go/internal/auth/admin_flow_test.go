package auth

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"golang.org/x/crypto/bcrypt"
)

func TestAdminLoginRefreshVerificationAndLogoutFlow(t *testing.T) {
	env := newAuthTestEnvironment(t)
	password, err := bcrypt.GenerateFromPassword([]byte("Adminpass1!"), 10)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	var adminID int64
	if err := env.db.QueryRow(`INSERT INTO users (name, email, password, is_admin)
		VALUES ('Test Admin', 'admin@example.test', $1, true) RETURNING id`, string(password)).Scan(&adminID); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	_, err = env.db.Exec(`INSERT INTO users (name, email, password, is_admin)
		VALUES ('Regular User', 'regular@example.test', $1, false)`, string(password))
	if err != nil {
		t.Fatalf("seed regular user: %v", err)
	}

	failedLogin := postAuthJSON(t, env.server.URL, "/api/admin/auth/login", map[string]string{
		"email": "admin@example.test", "password": "wrong",
	})
	requireStatus(t, failedLogin, http.StatusUnauthorized)
	regularLogin := postAuthJSON(t, env.server.URL, "/api/admin/auth/login", map[string]string{
		"email": "regular@example.test", "password": "Adminpass1!",
	})
	requireStatus(t, regularLogin, http.StatusUnauthorized)

	login := postAuthJSON(t, env.server.URL, "/api/admin/auth/login", map[string]string{
		"email": "admin@example.test", "password": "Adminpass1!",
	})
	accessCookie := responseCookie(t, login, "adminAccessToken")
	refreshCookie := responseCookie(t, login, "adminRefreshToken")
	if login.StatusCode != http.StatusOK {
		requireStatus(t, login, http.StatusOK)
	}
	login.Body.Close()
	if !accessCookie.HttpOnly || !refreshCookie.HttpOnly || !accessCookie.Secure || !refreshCookie.Secure {
		t.Fatal("admin tokens must be set as Secure, HttpOnly cookies")
	}

	var storedRefresh string
	if err := env.db.QueryRow("SELECT refresh_token FROM users WHERE id = $1", adminID).Scan(&storedRefresh); err != nil {
		t.Fatalf("read stored refresh token: %v", err)
	}
	if storedRefresh != refreshCookie.Value {
		t.Fatal("refresh cookie does not match persisted admin session token")
	}

	verifyRequest, err := http.NewRequest(http.MethodGet, env.server.URL+"/api/admin/auth/verify-token", nil)
	if err != nil {
		t.Fatalf("build verify request: %v", err)
	}
	verifyRequest.Header.Set("Authorization", "Bearer "+accessCookie.Value)
	verifyResponse, err := http.DefaultClient.Do(verifyRequest)
	if err != nil {
		t.Fatalf("verify admin token: %v", err)
	}
	var verification struct {
		Valid bool           `json:"valid"`
		Admin map[string]any `json:"admin"`
	}
	decodeAuthResponse(t, verifyResponse, &verification)
	if verifyResponse.StatusCode != http.StatusOK || !verification.Valid {
		t.Fatalf("admin verification response: status=%d valid=%v", verifyResponse.StatusCode, verification.Valid)
	}

	refreshRequest, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/admin/auth/refresh", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("build refresh request: %v", err)
	}
	refreshRequest.Header.Set("Content-Type", "application/json")
	refreshRequest.AddCookie(refreshCookie)
	refreshResponse, err := http.DefaultClient.Do(refreshRequest)
	if err != nil {
		t.Fatalf("refresh admin access token: %v", err)
	}
	refreshedAccess := responseCookie(t, refreshResponse, "adminAccessToken")
	requireStatus(t, refreshResponse, http.StatusOK)
	if refreshedAccess.Value == accessCookie.Value {
		t.Fatal("refresh should issue a new access token")
	}

	logoutRequest, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/admin/auth/logout", nil)
	if err != nil {
		t.Fatalf("build logout request: %v", err)
	}
	logoutRequest.AddCookie(refreshedAccess)
	logoutResponse, err := http.DefaultClient.Do(logoutRequest)
	if err != nil {
		t.Fatalf("logout admin: %v", err)
	}
	requireStatus(t, logoutResponse, http.StatusOK)
	var cleared sql.NullString
	if err := env.db.QueryRow("SELECT refresh_token FROM users WHERE id = $1", adminID).Scan(&cleared); err != nil {
		t.Fatalf("verify admin logout persistence: %v", err)
	}
	if cleared.Valid {
		t.Fatal("admin refresh token was not cleared during logout")
	}

	noToken := getAuth(t, env.server.URL, "/api/admin/auth/verify-token")
	requireStatus(t, noToken, http.StatusUnauthorized)
}

func TestAdminVerifyUsesAuthorizationHeaderBeforeCookie(t *testing.T) {
	env := newAuthTestEnvironment(t)
	password, err := bcrypt.GenerateFromPassword([]byte("Adminpass1!"), 10)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	var adminID int64
	err = env.db.QueryRow(`INSERT INTO users (name, email, password, is_admin, last_ip)
		VALUES ('Test Admin', 'admin@example.test', $1, true, '203.0.113.8') RETURNING id`, string(password)).Scan(&adminID)
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	service, err := NewService(env.db, config.Config{
		JWTSecret:        "test-access-signing-key",
		JWTRefreshSecret: "test-refresh-signing-key",
		JWTExpires:       "2h",
	}, Limiters{}, env.email)
	if err != nil {
		t.Fatalf("construct auth service: %v", err)
	}
	claims := jwt.MapClaims{"id": adminID, "email": "admin@example.test", "is_admin": true}
	accessToken, err := service.signAccess(cloneClaims(claims), time.Hour)
	if err != nil {
		t.Fatalf("sign test access token: %v", err)
	}
	refreshToken, err := service.signRefresh(cloneClaims(claims), 24*time.Hour)
	if err != nil {
		t.Fatalf("sign test refresh token: %v", err)
	}
	if _, err := env.db.Exec("UPDATE users SET refresh_token = $1 WHERE id = $2", refreshToken, adminID); err != nil {
		t.Fatalf("persist refresh token: %v", err)
	}
	request, err := http.NewRequest(http.MethodGet, env.server.URL+"/api/admin/auth/verify-token", nil)
	if err != nil {
		t.Fatalf("build verify request: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.AddCookie(&http.Cookie{Name: "adminAccessToken", Value: "invalid-cookie-token"})
	request.Header.Set("X-Client-IP", "203.0.113.8")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("send verify request: %v", err)
	}
	requireStatus(t, response, http.StatusOK)
}
