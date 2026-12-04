package auth

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

type claimsContextKey struct{}

func (s *Service) UserAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := cookieOrBearer(r, "token", false)
		if raw == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Access denied. No token provided."})
			return
		}
		claims, err := parseToken(raw, s.cfg.JWTSecret)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid token."})
			return
		}
		next.ServeHTTP(w, withClaims(r, claims))
	})
}

// LocationAuth mirrors the legacy location router's general JWT middleware:
// it accepts the adminAccessToken cookie or a bearer token without requiring
// an administrator role.
func (s *Service) LocationAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := cookieOrBearer(r, "adminAccessToken", true)
		if raw == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "No token provided"})
			return
		}
		claims, err := parseToken(raw, s.cfg.JWTSecret)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid or expired token"})
			return
		}
		next.ServeHTTP(w, withClaims(r, claims))
	})
}

func (s *Service) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := cookieOrBearer(r, "adminAccessToken", true)
		if raw == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "No token provided"})
			return
		}
		claims, err := parseToken(raw, s.cfg.JWTSecret)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid or expired token"})
			return
		}
		next.ServeHTTP(w, withClaims(r, claims))
	})
}

func (s *Service) VerifyAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := cookieOrBearer(r, "adminAccessToken", true)
		if raw == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "No token provided"})
			return
		}
		claims, err := parseToken(raw, s.cfg.JWTSecret)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid or expired token"})
			return
		}
		if !tokenAdmin(claims) {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Access denied: not an admin"})
			return
		}
		next.ServeHTTP(w, withClaims(r, claims))
	})
}

func (s *Service) VendorAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := cookieOrBearer(r, "vendorToken", false)
		if raw == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Access denied. No token provided."})
			return
		}
		claims, err := parseToken(raw, s.cfg.JWTSecret)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid token"})
			return
		}
		if tokenRole(claims) != "vendor" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Access denied. Vendors only."})
			return
		}
		next.ServeHTTP(w, withClaims(r, claims))
	})
}

func (s *Service) verifyAdminToken(w http.ResponseWriter, r *http.Request) {
	raw := ""
	if fields := strings.Fields(r.Header.Get("Authorization")); len(fields) == 2 {
		raw = fields[1]
	}
	if raw == "" {
		if cookie, err := r.Cookie("adminAccessToken"); err == nil {
			raw = cookie.Value
		}
	}
	if raw == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "No token provided"})
		return
	}
	claims, err := parseToken(raw, s.cfg.JWTSecret)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid or expired token"})
		return
	}
	if !tokenAdmin(claims) {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Not an admin"})
		return
	}
	id, ok := tokenID(claims)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Admin session not found"})
		return
	}
	var lastIP, refreshToken sql.NullString
	err = s.db.QueryRowContext(r.Context(),
		"SELECT last_ip, refresh_token FROM users WHERE id = $1 AND is_admin = true", sqlID(id),
	).Scan(&lastIP, &refreshToken)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Admin session not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	currentIP := adminClientIP(r)
	if lastIP.Valid && currentIP != "" && lastIP.String != currentIP {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "IP changed, please log in again"})
		return
	}
	if !refreshToken.Valid || refreshToken.String == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Session expired, please log in again"})
		return
	}
	refreshClaims, err := parseToken(refreshToken.String, s.cfg.JWTRefreshSecret)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Session expired, please log in again"})
		return
	}
	accessIssuedAt, hasAccessIssuedAt := numericClaim(claims, "iat")
	refreshIssuedAt, hasRefreshIssuedAt := numericClaim(refreshClaims, "iat")
	if hasAccessIssuedAt && hasRefreshIssuedAt && accessIssuedAt < refreshIssuedAt {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Session replaced by a newer login"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "admin": claims})
}

func ClaimsFromRequest(r *http.Request) (jwt.MapClaims, bool) {
	claims, ok := r.Context().Value(claimsContextKey{}).(jwt.MapClaims)
	return claims, ok
}

// UserIDFromRequest returns the authenticated user id when a token claim has
// one, normalized for database/sql. Falsey claims are treated as absent to
// preserve the source controllers' user_id fallback behavior.
func UserIDFromRequest(r *http.Request) (any, bool) {
	claims, ok := ClaimsFromRequest(r)
	if !ok {
		return nil, false
	}
	id, ok := tokenID(claims)
	if !ok {
		return nil, false
	}
	id = sqlID(id)
	switch value := id.(type) {
	case nil:
		return nil, false
	case string:
		if strings.TrimSpace(value) == "" {
			return nil, false
		}
	case int:
		if value == 0 {
			return nil, false
		}
	case int64:
		if value == 0 {
			return nil, false
		}
	case float64:
		if value == 0 {
			return nil, false
		}
	}
	return id, true
}

func cookieOrBearer(r *http.Request, cookieName string, adminHeader bool) string {
	if cookie, err := r.Cookie(cookieName); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	header := r.Header.Get("Authorization")
	if adminHeader {
		fields := strings.Split(header, " ")
		if len(fields) > 1 {
			return fields[1]
		}
		return ""
	}
	return strings.TrimPrefix(header, "Bearer ")
}

func withClaims(r *http.Request, claims jwt.MapClaims) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), claimsContextKey{}, claims))
}

func adminClientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Client-IP"); ip != "" {
		return ip
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if first, _, found := strings.Cut(forwarded, ","); found {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(forwarded)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
