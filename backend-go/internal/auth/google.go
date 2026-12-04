package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const googleTokenInfoURL = "https://oauth2.googleapis.com/tokeninfo"

var (
	errGoogleTokenInvalid       = errors.New("Google ID token is invalid")
	errGoogleVerificationFailed = errors.New("Google token verification failed")
)

type googleIdentity struct {
	Audience      string          `json:"aud"`
	Subject       string          `json:"sub"`
	Email         string          `json:"email"`
	Name          string          `json:"name"`
	EmailVerified json.RawMessage `json:"email_verified"`
	ExpiresAt     json.RawMessage `json:"exp"`
}

func (s *Service) googleLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.GoogleClientID == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Google sign-in is not configured."})
		return
	}

	var input struct {
		IDToken string `json:"id_token"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.IDToken) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Google ID token is required."})
		return
	}

	identity, err := s.verifyGoogleIDToken(r, input.IDToken)
	if errors.Is(err, errGoogleTokenInvalid) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid Google ID token."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"message": "Google sign-in verification is unavailable."})
		return
	}

	email := strings.ToLower(strings.TrimSpace(identity.Email))
	name := strings.TrimSpace(identity.Name)
	if name == "" {
		name = "Google User"
	}
	randomPassword, err := randomGooglePasswordHash()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during Google sign-in."})
		return
	}

	var user userRecord
	err = s.db.QueryRowContext(r.Context(),
		`INSERT INTO users (name, email, password)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (email) DO UPDATE
		 SET name = COALESCE(NULLIF(users.name, ''), EXCLUDED.name)
		 RETURNING id, name, email, password`,
		name, email, string(randomPassword),
	).Scan(&user.id, &user.name, &user.email, &user.password)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during Google sign-in."})
		return
	}

	const googleAccessTTL = 2 * time.Hour
	token, err := s.signAccess(userClaims(user, true), googleAccessTTL)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error during Google sign-in."})
		return
	}
	s.setCookie(w, "token", token, googleAccessTTL)
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Google sign-in successful",
		"user":    publicUser(user, true),
	})
}

func (s *Service) verifyGoogleIDToken(r *http.Request, idToken string) (googleIdentity, error) {
	endpoint, err := url.Parse(s.googleTokenInfoURL)
	if err != nil {
		return googleIdentity{}, fmt.Errorf("%w: invalid verification endpoint", errGoogleVerificationFailed)
	}
	query := endpoint.Query()
	query.Set("id_token", idToken)
	endpoint.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return googleIdentity{}, fmt.Errorf("%w: create verification request", errGoogleVerificationFailed)
	}
	response, err := s.googleHTTPClient.Do(request)
	if err != nil {
		return googleIdentity{}, fmt.Errorf("%w: request provider", errGoogleVerificationFailed)
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest && response.StatusCode < http.StatusInternalServerError {
		return googleIdentity{}, errGoogleTokenInvalid
	}
	if response.StatusCode != http.StatusOK {
		return googleIdentity{}, fmt.Errorf("%w: provider returned HTTP %d", errGoogleVerificationFailed, response.StatusCode)
	}

	var identity googleIdentity
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&identity); err != nil {
		return googleIdentity{}, fmt.Errorf("%w: decode provider response", errGoogleVerificationFailed)
	}
	if identity.Audience != s.cfg.GoogleClientID ||
		strings.TrimSpace(identity.Subject) == "" ||
		strings.TrimSpace(identity.Email) == "" ||
		!googleEmailVerified(identity.EmailVerified) ||
		!googleTokenIsCurrent(identity.ExpiresAt, s.now()) {
		return googleIdentity{}, errGoogleTokenInvalid
	}
	return identity, nil
}

func googleEmailVerified(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err == nil {
		return value
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(text), "true")
}

func googleTokenIsCurrent(raw json.RawMessage, now time.Time) bool {
	if len(raw) == 0 {
		return false
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		text = string(raw)
	}
	expiresAt, err := strconv.ParseInt(strings.Trim(text, `"`), 10, 64)
	return err == nil && expiresAt > now.Unix()
}

func randomGooglePasswordHash() ([]byte, error) {
	randomValue := make([]byte, 32)
	if _, err := rand.Read(randomValue); err != nil {
		return nil, fmt.Errorf("generate password for Google account: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(randomValue)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password for Google account: %w", err)
	}
	return hash, nil
}
