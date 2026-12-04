package auth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGoogleSignInProvisionsAndReusesPostgresUser(t *testing.T) {
	env := newAuthTestEnvironment(t)
	env.service.cfg.GoogleClientID = "google-client"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tokeninfo" || r.URL.Query().Get("id_token") != "google-test-token" {
			t.Errorf("unexpected Google verification request: %s", r.URL.String())
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":            "google-subject",
			"aud":            "google-client",
			"email":          "Google.User@example.test",
			"name":           "Google User",
			"email_verified": true,
			"exp":            time.Now().Add(time.Hour).Unix(),
		})
	}))
	defer provider.Close()
	env.service.googleHTTPClient = provider.Client()
	env.service.googleTokenInfoURL = provider.URL + "/tokeninfo"

	var first struct {
		User map[string]any `json:"user"`
	}
	response := postAuthJSON(t, env.server.URL, "/api/auth/google", map[string]string{
		"id_token": "google-test-token",
	})
	if response.StatusCode != http.StatusOK {
		body := response.Body
		defer body.Close()
		t.Fatalf("Google sign-in status = %d, want 200", response.StatusCode)
	}
	cookie := responseCookie(t, response, "token")
	if !cookie.HttpOnly || !cookie.Secure {
		t.Fatal("Google sign-in cookie must be HttpOnly and Secure")
	}
	decodeAuthResponse(t, response, &first)
	userID := fmt.Sprint(first.User["id"])
	if first.User["email"] != "google.user@example.test" || userID == "" {
		t.Fatalf("first Google user response = %#v", first.User)
	}
	claims, err := parseToken(cookie.Value, "test-access-signing-key")
	if err != nil || fmt.Sprint(claims["id"]) != userID {
		t.Fatalf("Google access token claims = %#v, error = %v", claims, err)
	}

	var storedPassword string
	if err := env.db.QueryRow("SELECT password FROM users WHERE id::text = $1", userID).Scan(&storedPassword); err != nil {
		t.Fatalf("read Google user's password hash: %v", err)
	}
	if !strings.HasPrefix(storedPassword, "$2") {
		t.Fatalf("Google-only account password is not bcrypt-hashed: %q", storedPassword)
	}

	var second struct {
		User map[string]any `json:"user"`
	}
	response = postAuthJSON(t, env.server.URL, "/api/auth/google", map[string]string{
		"id_token": "google-test-token",
	})
	if response.StatusCode != http.StatusOK {
		requireStatus(t, response, http.StatusOK)
	}
	decodeAuthResponse(t, response, &second)
	if fmt.Sprint(second.User["id"]) != userID {
		t.Fatalf("repeat Google sign-in returned user %v, want %s", second.User["id"], userID)
	}
	var userCount int
	if err := env.db.QueryRow("SELECT count(*) FROM users WHERE email = $1", "google.user@example.test").Scan(&userCount); err != nil {
		t.Fatalf("count provisioned Google users: %v", err)
	}
	if userCount != 1 {
		t.Fatalf("Google user count = %d, want 1", userCount)
	}
}
