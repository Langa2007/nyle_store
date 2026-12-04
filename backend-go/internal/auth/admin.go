package auth

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func (s *Service) adminLogin(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decodeJSON(w, r, &input) {
		return
	}
	ip := adminClientIP(r)
	var admin userRecord
	var isAdmin bool
	err := s.db.QueryRowContext(r.Context(),
		"SELECT id, name, email, password, is_admin FROM users WHERE email = $1 AND is_admin = true",
		input.Email,
	).Scan(&admin.id, &admin.name, &admin.email, &admin.password, &isAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Admin not found or not authorized"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	if !admin.password.Valid || bcrypt.CompareHashAndPassword([]byte(admin.password.String), []byte(input.Password)) != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid credentials"})
		return
	}

	if _, err := s.db.ExecContext(r.Context(), "UPDATE users SET last_ip = $1 WHERE id = $2", ip, admin.id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	claims := jwt.MapClaims{"id": admin.id, "email": admin.email, "is_admin": true}
	accessToken, err := s.signAccess(cloneClaims(claims), 2*time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	refreshToken, err := s.signRefresh(cloneClaims(claims), 24*time.Hour)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE users SET refresh_token = $1 WHERE id = $2", refreshToken, admin.id,
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	s.setCookie(w, "adminAccessToken", accessToken, 2*time.Hour)
	s.setCookie(w, "adminRefreshToken", refreshToken, 24*time.Hour)
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Login successful",
		"admin": map[string]any{
			"id": admin.id, "email": admin.email, "name": admin.name, "last_ip": ip,
		},
	})
}

func (s *Service) refreshAdminToken(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("adminRefreshToken")
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "No refresh token provided"})
		return
	}
	claims, err := parseToken(cookie.Value, s.cfg.JWTRefreshSecret)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid or expired refresh token"})
		return
	}
	id, ok := tokenID(claims)
	if !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid refresh token"})
		return
	}
	ip := adminClientIP(r)
	var admin userRecord
	var lastIP sql.NullString
	err = s.db.QueryRowContext(r.Context(), `SELECT id, name, email, password, last_ip
		FROM users WHERE id = $1 AND refresh_token = $2 AND is_admin = true`, sqlID(id), cookie.Value,
	).Scan(&admin.id, &admin.name, &admin.email, &admin.password, &lastIP)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid refresh token"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid or expired refresh token"})
		return
	}
	if !lastIP.Valid || lastIP.String != ip {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "IP mismatch, login required"})
		return
	}
	newAccessToken, err := s.signAccess(jwt.MapClaims{
		"id": admin.id, "email": admin.email, "is_admin": true,
	}, time.Hour)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Invalid or expired refresh token"})
		return
	}
	s.setCookie(w, "adminAccessToken", newAccessToken, time.Hour)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Token refreshed"})
}

func (s *Service) adminLogout(w http.ResponseWriter, r *http.Request) {
	clearCookie(w, "adminAccessToken")
	clearCookie(w, "adminRefreshToken")
	cookie, err := r.Cookie("adminAccessToken")
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out (no token found)"})
		return
	}
	claims, err := parseToken(cookie.Value, s.cfg.JWTSecret)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out (token invalid)"})
		return
	}
	id, ok := tokenID(claims)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out (token invalid)"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(), "UPDATE users SET refresh_token = NULL WHERE id = $1", sqlID(id)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out successfully"})
}

func cloneClaims(claims jwt.MapClaims) jwt.MapClaims {
	copy := make(jwt.MapClaims, len(claims))
	for key, value := range claims {
		copy[key] = value
	}
	return copy
}

func sqlID(value any) any {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case string:
		return strings.TrimSpace(typed)
	default:
		return value
	}
}
