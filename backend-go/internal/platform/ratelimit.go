package platform

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type RateLimiter struct {
	max     int
	window  time.Duration
	message string
	mu      sync.Mutex
	clients map[string]rateLimitEntry
}

type rateLimitEntry struct {
	count   int
	resetAt time.Time
}

type RouteLimiters struct {
	Public         *RateLimiter
	Auth           *RateLimiter
	OTPSend        *RateLimiter
	PasswordReset  *RateLimiter
	VendorApply    *RateLimiter
	Contact        *RateLimiter
	Newsletter     *RateLimiter
	Report         *RateLimiter
	CartMutation   *RateLimiter
	OrderCreation  *RateLimiter
	Search         *RateLimiter
	AdminAction    *RateLimiter
	VendorMutation *RateLimiter
}

func NewRateLimiter(max int, window time.Duration, message string) *RateLimiter {
	return &RateLimiter{
		max:     max,
		window:  window,
		message: message,
		clients: make(map[string]rateLimitEntry),
	}
}

func NewRouteLimiters(publicMax int) RouteLimiters {
	return RouteLimiters{
		Public:         newPublicRateLimiter(publicMax),
		Auth:           NewRateLimiter(10, 15*time.Minute, "Too many authentication attempts. Please try again later."),
		OTPSend:        NewRateLimiter(5, 10*time.Minute, "Too many OTP requests. Please wait before trying again."),
		PasswordReset:  NewRateLimiter(6, 30*time.Minute, "Too many password reset attempts. Please wait and try again."),
		VendorApply:    NewRateLimiter(5, time.Hour, "Too many vendor application attempts. Please try again later."),
		Contact:        NewRateLimiter(10, 30*time.Minute, "Slow down, too many contact attempts."),
		Newsletter:     NewRateLimiter(8, time.Hour, "Too many newsletter requests. Please try again later."),
		Report:         NewRateLimiter(3, time.Hour, "Daily limit reached for problem reports (3 per hour). If you have more issues, please call admin/support for assistance."),
		CartMutation:   NewRateLimiter(90, 15*time.Minute, "Too many cart updates. Please slow down."),
		OrderCreation:  NewRateLimiter(20, 15*time.Minute, "Too many order requests. Please try again later."),
		Search:         NewRateLimiter(60, 10*time.Minute, "Too many search requests. Please slow down."),
		AdminAction:    NewRateLimiter(60, 15*time.Minute, "Too many admin actions. Please slow down."),
		VendorMutation: NewRateLimiter(40, 15*time.Minute, "Too many product changes. Please slow down."),
	}
}

func (limiter *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		key := clientIP(r)

		limiter.mu.Lock()
		entry := limiter.clients[key]
		if !now.Before(entry.resetAt) {
			entry = rateLimitEntry{resetAt: now.Add(limiter.window)}
		}
		entry.count++
		limiter.clients[key] = entry
		if len(limiter.clients) > 10000 {
			for client, clientEntry := range limiter.clients {
				if !now.Before(clientEntry.resetAt) {
					delete(limiter.clients, client)
				}
			}
		}
		remaining := limiter.max - entry.count
		resetSeconds := int(math.Ceil(time.Until(entry.resetAt).Seconds()))
		limiter.mu.Unlock()

		if remaining < 0 {
			remaining = 0
		}
		w.Header().Set("RateLimit-Limit", strconv.Itoa(limiter.max))
		w.Header().Set("RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("RateLimit-Reset", strconv.Itoa(max(resetSeconds, 0)))
		w.Header().Set("RateLimit-Policy", fmt.Sprintf("%d;w=%d", limiter.max, int(limiter.window.Seconds())))

		if entry.count > limiter.max {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"message": limiter.message})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func publicAPIRateLimit(cfgMax int, next http.Handler) http.Handler {
	limiter := newPublicRateLimiter(cfgMax)
	wrapped := limiter.Middleware(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !isAPIPath(path) || isSafeReadMethod(r.Method) || isAuthOrRecoveryPath(path) {
			next.ServeHTTP(w, r)
			return
		}
		wrapped.ServeHTTP(w, r)
	})
}

func newPublicRateLimiter(max int) *RateLimiter {
	if max < 1 {
		max = 600
	}
	return NewRateLimiter(max, 15*time.Minute, "Too many requests, please try again later.")
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func isSafeReadMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func isAuthOrRecoveryPath(path string) bool {
	for _, prefix := range []string{
		"/api/auth",
		"/api/admin/auth",
		"/api/vendor/auth",
		"/api/password-reset",
		"/api/user/password-reset",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
		addresses := strings.Split(forwarded, ",")
		for i := len(addresses) - 1; i >= 0; i-- {
			if address := strings.TrimSpace(addresses[i]); address != "" {
				return address
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
