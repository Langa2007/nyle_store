package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

type Middleware func(http.Handler) http.Handler

type Limiters struct {
	Auth          Middleware
	OTP           Middleware
	PasswordReset Middleware
}

type Email struct {
	From    string
	To      string
	Subject string
	HTML    string
	Text    string
}

type EmailSender interface {
	Send(context.Context, Email) error
}

type Service struct {
	db                 *sql.DB
	cfg                config.Config
	email              EmailSender
	accessTTL          time.Duration
	limiters           Limiters
	now                func() time.Time
	googleHTTPClient   *http.Client
	googleTokenInfoURL string
}

func NewService(db *sql.DB, cfg config.Config, limiters Limiters, email EmailSender) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("authentication database is required")
	}
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		return nil, fmt.Errorf("JWT_SECRET is required for authentication")
	}
	if strings.TrimSpace(cfg.JWTRefreshSecret) == "" {
		return nil, fmt.Errorf("JWT_REFRESH_SECRET is required for authentication")
	}
	accessTTL, err := parseJWTDuration(cfg.JWTExpires)
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_EXPIRES: %w", err)
	}
	if email == nil {
		email = ResendSender{
			APIKey: cfg.ResendAPIKey,
			Client: &http.Client{Timeout: 10 * time.Second},
		}
	}
	return &Service{
		db:                 db,
		cfg:                cfg,
		email:              email,
		accessTTL:          accessTTL,
		limiters:           limiters,
		now:                time.Now,
		googleHTTPClient:   &http.Client{Timeout: 5 * time.Second},
		googleTokenInfoURL: googleTokenInfoURL,
	}, nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/auth/register", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.registerCookieUser)))
	mux.Handle("POST /api/auth/login", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.loginCookieUser)))
	mux.Handle("POST /api/auth/google", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.googleLogin)))
	mux.Handle("POST /api/users/register", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.registerBodyUser)))
	mux.Handle("POST /api/users/login", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.loginBodyUser)))
	mux.HandleFunc("GET /api/user/{id}", s.getProfile)
	mux.Handle("PUT /api/user/{id}", s.UserAuth(http.HandlerFunc(s.updateProfile)))
	mux.Handle("POST /api/user/register", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.registerLegacyUser)))
	mux.HandleFunc("POST /api/user/cookie-preferences", s.updateCookiePreferences)

	mux.Handle("POST /api/admin/auth/login", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.adminLogin)))
	mux.Handle("POST /api/admin/auth/refresh", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.refreshAdminToken)))
	mux.Handle("POST /api/admin/auth/refresh-token", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.refreshAdminToken)))
	mux.HandleFunc("POST /api/admin/auth/logout", s.adminLogout)
	mux.HandleFunc("GET /api/admin/auth/verify-token", s.verifyAdminToken)

	mux.Handle("POST /api/vendor/auth/signup", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.vendorSignup)))
	mux.Handle("POST /api/vendor/auth/login", s.withLimiter(s.limiters.Auth, s.withLimiter(s.limiters.OTP, http.HandlerFunc(s.vendorLogin))))
	mux.Handle("POST /api/vendor/auth/login/verify-otp", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.verifyLoginOTP)))
	mux.Handle("POST /api/vendor/auth/login/resend-otp", s.withLimiter(s.limiters.Auth, s.withLimiter(s.limiters.OTP, http.HandlerFunc(s.resendLoginOTP))))
	mux.Handle("POST /api/vendor/auth/verify-token", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.verifyVendorCode)))
	mux.Handle("POST /api/vendor/auth/magic-login", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.magicLogin)))
	mux.Handle("POST /api/vendor/auth/resend-code", s.withLimiter(s.limiters.Auth, http.HandlerFunc(s.resendVendorCode)))
	mux.HandleFunc("POST /api/vendor/auth/logout", s.vendorLogout)
	mux.Handle("GET /api/vendor/auth/verify-session", s.VendorAuth(http.HandlerFunc(s.verifyVendorSession)))
	mux.Handle("GET /api/vendor/auth/notification-summary", s.VendorAuth(http.HandlerFunc(s.vendorNotificationSummary)))

	for _, path := range []string{
		"/api/password-reset/auth/forgot-password",
		"/api/password-reset/auth/verify-reset-code",
		"/api/password-reset/auth/reset-password",
		"/api/password-reset/auth/resend-reset-code",
		"/api/user/password-reset/auth/forgot-password",
		"/api/user/password-reset/auth/reset-password",
	} {
		mux.Handle("POST "+path, s.withLimiter(s.limiters.PasswordReset, http.HandlerFunc(s.userPasswordReset)))
	}
	for _, path := range []string{
		"/api/password-reset/vendor/auth/forgot-password",
		"/api/password-reset/vendor/auth/verify-reset-code",
		"/api/password-reset/vendor/auth/reset-password",
		"/api/password-reset/vendor/auth/resend-reset-code",
		"/api/vendor/auth/forgot-password",
		"/api/vendor/auth/verify-reset-code",
		"/api/vendor/auth/reset-password",
		"/api/vendor/auth/resend-reset-code",
	} {
		mux.Handle("POST "+path, s.withLimiter(s.limiters.PasswordReset, http.HandlerFunc(s.vendorPasswordReset)))
	}
}

func (s *Service) withLimiter(middleware Middleware, next http.Handler) http.Handler {
	if middleware == nil {
		return next
	}
	return middleware(next)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		return
	}
}

func (s *Service) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteNoneMode,
		MaxAge:   int(maxAge.Seconds()),
	})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteNoneMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
}
