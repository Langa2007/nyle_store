package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCustomerRegistrationAndPasswordResetFlow(t *testing.T) {
	env := newAuthTestEnvironment(t)

	register := postAuthJSON(t, env.server.URL, "/api/auth/register", map[string]string{
		"name": "Test Customer", "email": "customer@example.test", "password": "Oldpass1!",
	})
	accessCookie := responseCookie(t, register, "token")
	var userResponse struct {
		User struct {
			ID    int64  `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	decodeAuthResponse(t, register, &userResponse)
	if register.StatusCode != http.StatusCreated {
		t.Fatalf("registration status = %d, want %d", register.StatusCode, http.StatusCreated)
	}
	if !accessCookie.HttpOnly || !accessCookie.Secure {
		t.Fatal("registration auth cookie must be HttpOnly and Secure")
	}
	login := postAuthJSON(t, env.server.URL, "/api/auth/login", map[string]string{
		"email": "customer@example.test", "password": "wrong-password",
	})
	requireStatus(t, login, http.StatusUnauthorized)

	login = postAuthJSON(t, env.server.URL, "/api/auth/login", map[string]string{
		"email": "customer@example.test", "password": "Oldpass1!",
	})
	requireStatus(t, login, http.StatusOK)
	login.Body.Close()

	if userResponse.User.ID == 0 || userResponse.User.Email != "customer@example.test" {
		t.Fatalf("registration response user = %+v", userResponse.User)
	}
	preferences := postAuthJSON(t, env.server.URL, "/api/user/cookie-preferences", map[string]any{
		"user_id": userResponse.User.ID, "preferences": map[string]bool{"analytics": true},
	})
	requireStatus(t, preferences, http.StatusOK)
	var storedPreferences string
	if err := env.db.QueryRow("SELECT cookie_preferences::text FROM users WHERE id = $1", userResponse.User.ID).Scan(&storedPreferences); err != nil {
		t.Fatalf("read persisted cookie preferences: %v", err)
	}
	if storedPreferences != `{"analytics": true}` {
		t.Fatalf("persisted cookie preferences = %q", storedPreferences)
	}
	profile := getAuth(t, env.server.URL, "/api/user/"+fmt.Sprint(userResponse.User.ID))
	var profileResponse map[string]any
	decodeAuthResponse(t, profile, &profileResponse)
	if profile.StatusCode != http.StatusOK || profileResponse["email"] != "customer@example.test" {
		t.Fatalf("user profile response: status=%d body=%v", profile.StatusCode, profileResponse)
	}

	updatedProfile := putAuthJSON(t, env.server.URL, "/api/user/"+fmt.Sprint(userResponse.User.ID), map[string]string{
		"name": "Updated Customer", "phone": "+254700000000",
	}, accessCookie)
	var updatedProfileResponse map[string]any
	decodeAuthResponse(t, updatedProfile, &updatedProfileResponse)
	if updatedProfile.StatusCode != http.StatusOK ||
		updatedProfileResponse["name"] != "Updated Customer" ||
		updatedProfileResponse["phone"] != "+254700000000" {
		t.Fatalf("updated profile response: status=%d body=%v", updatedProfile.StatusCode, updatedProfileResponse)
	}

	var storedName, storedPhone string
	if err := env.db.QueryRow("SELECT name, phone FROM users WHERE id = $1", userResponse.User.ID).Scan(&storedName, &storedPhone); err != nil {
		t.Fatalf("read updated user profile: %v", err)
	}
	if storedName != "Updated Customer" || storedPhone != "+254700000000" {
		t.Fatalf("stored profile = name %q, phone %q", storedName, storedPhone)
	}

	var storedPassword string
	if err := env.db.QueryRow("SELECT password FROM users WHERE id = $1", userResponse.User.ID).Scan(&storedPassword); err != nil {
		t.Fatalf("read persisted user: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(storedPassword), []byte("Oldpass1!")) != nil {
		t.Fatal("persisted registration password does not match")
	}

	bodyRegistration := postAuthJSON(t, env.server.URL, "/api/users/register", map[string]string{
		"name": "Token Customer", "email": "token-customer@example.test", "password": "Tokenpass1!",
	})
	requireStatus(t, bodyRegistration, http.StatusCreated)
	bodyRegistration.Body.Close()
	bodyLogin := postAuthJSON(t, env.server.URL, "/api/users/login", map[string]string{
		"email": "token-customer@example.test", "password": "Tokenpass1!",
	})
	var tokenResponse struct {
		Token string `json:"token"`
	}
	decodeAuthResponse(t, bodyLogin, &tokenResponse)
	if bodyLogin.StatusCode != http.StatusOK || tokenResponse.Token == "" {
		t.Fatalf("body-token login response: status=%d token-present=%v", bodyLogin.StatusCode, tokenResponse.Token != "")
	}
	if _, err := parseToken(tokenResponse.Token, "test-access-signing-key"); err != nil {
		t.Fatalf("body-token login returned invalid JWT: %v", err)
	}

	duplicate := postAuthJSON(t, env.server.URL, "/api/auth/register", map[string]string{
		"email": "customer@example.test", "password": "Otherpass1!",
	})
	requireStatus(t, duplicate, http.StatusConflict)

	forgot := postAuthJSON(t, env.server.URL, "/api/password-reset/auth/forgot-password", map[string]string{
		"email": "customer@example.test",
	})
	requireStatus(t, forgot, http.StatusOK)
	forgot.Body.Close()
	code := verificationCode(t, env.email.lastEmail(t).HTML)

	verify := postAuthJSON(t, env.server.URL, "/api/password-reset/auth/verify-reset-code", map[string]string{
		"email": "customer@example.test", "code": code,
	})
	var verifyResponse struct {
		ResetToken string `json:"reset_token"`
	}
	if verify.StatusCode != http.StatusOK {
		requireStatus(t, verify, http.StatusOK)
	}
	decodeAuthResponse(t, verify, &verifyResponse)
	if verifyResponse.ResetToken == "" {
		t.Fatal("verification response did not contain a reset token")
	}

	reset := postAuthJSON(t, env.server.URL, "/api/password-reset/auth/reset-password", map[string]string{
		"reset_token": verifyResponse.ResetToken, "newPassword": "Newpass2!",
	})
	requireStatus(t, reset, http.StatusOK)

	if err := env.db.QueryRow("SELECT password FROM users WHERE email = $1", "customer@example.test").Scan(&storedPassword); err != nil {
		t.Fatalf("read reset password: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(storedPassword), []byte("Newpass2!")) != nil {
		t.Fatal("password reset was not persisted")
	}
	var remainingTokens int
	if err := env.db.QueryRow("SELECT COUNT(*) FROM password_reset_tokens WHERE user_type = 'user'").Scan(&remainingTokens); err != nil {
		t.Fatalf("count reset tokens: %v", err)
	}
	if remainingTokens != 0 {
		t.Fatalf("remaining reset tokens = %d, want 0", remainingTokens)
	}

	oldLogin := postAuthJSON(t, env.server.URL, "/api/auth/login", map[string]string{
		"email": "customer@example.test", "password": "Oldpass1!",
	})
	requireStatus(t, oldLogin, http.StatusUnauthorized)
	newLogin := postAuthJSON(t, env.server.URL, "/api/auth/login", map[string]string{
		"email": "customer@example.test", "password": "Newpass2!",
	})
	requireStatus(t, newLogin, http.StatusOK)
	newLogin.Body.Close()

	var persistedCount int
	err := env.db.QueryRow("SELECT COUNT(*) FROM users WHERE email = $1", "customer@example.test").Scan(&persistedCount)
	if err != nil {
		t.Fatalf("verify account remains persisted: %v", err)
	}
	if persistedCount != 1 {
		t.Fatalf("persisted account count = %d, want 1", persistedCount)
	}
}

func putAuthJSON(t *testing.T, endpoint, path string, body any, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	request, err := http.NewRequest(http.MethodPut, endpoint+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("send PUT request to %s: %v", path, err)
	}
	return response
}
