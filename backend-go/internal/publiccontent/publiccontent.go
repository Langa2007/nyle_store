package publiccontent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type Middleware func(http.Handler) http.Handler

type Limiters struct {
	Newsletter  Middleware
	AdminAction Middleware
	Search      Middleware
	Contact     Middleware
	Report      Middleware
}

type RouteOptions struct {
	UserAuth    Middleware
	VerifyAdmin Middleware
	Limiters    Limiters
	AdminEmail  string
}

type EmailSender interface {
	Send(context.Context, auth.Email) error
}

type Service struct {
	db          *sql.DB
	email       EmailSender
	wait        func(context.Context, time.Duration) error
	userAuth    Middleware
	verifyAdmin Middleware
	limiters    Limiters
	adminEmail  string
}

type heroSlide struct {
	Title      string
	Subtitle   string
	ImageURL   string
	ButtonText string
	ButtonLink string
	OrderIndex int
}

var defaultHeroSlides = []heroSlide{
	{"Discover Amazing Products Daily", "Your premier destination for quality products from trusted vendors across Kenya.", "https://images.unsplash.com/photo-1607082348824-0a96f2a4b9da?q=80&w=2070&auto=format&fit=crop", "Start Shopping", "#products", 0},
	{"Smart Home, Smart Living", "Experience the future with our curated collection of smart appliances.", "https://images.unsplash.com/photo-1592924357228-91a4daadcfea?ixlib=rb-4.0.3&auto=format&fit=crop&w=1200&q=80", "View Appliances", "#products", 1},
	{"Elevate Your Style", "New arrivals in fashion. Trendy, authentic, and affordable.", "https://images.unsplash.com/photo-1441986300917-64674bd600d8?q=80&w=2070&auto=format&fit=crop", "Browse Fashion", "#products", 2},
	{"Modern Tech Essentials", "Gadgets that power your productivity and entertainment.", "https://images.unsplash.com/photo-1498049794561-7780e7231661?q=80&w=2070&auto=format&fit=crop", "Shop Tech", "#products", 3},
	{"Quality for Your Family", "Everything you need for a comfortable and happy home.", "https://images.unsplash.com/photo-1556911220-e15201887572?q=80&w=2070&auto=format&fit=crop", "Explore Home", "#products", 4},
}

var newsletterEmailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]{2,}$`)

func NewService(db *sql.DB, sender EmailSender, options ...RouteOptions) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("content database is required")
	}
	service := &Service{
		db:    db,
		email: sender,
		wait:  waitContext,
	}
	if len(options) > 0 {
		service.userAuth = options[0].UserAuth
		service.verifyAdmin = options[0].VerifyAdmin
		service.limiters = options[0].Limiters
		service.adminEmail = options[0].AdminEmail
	}
	return service, nil
}

// EnsureSchema mirrors the source runtime's additive, create-if-missing tables.
func EnsureSchema(ctx context.Context, db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS newsletter_subscribers (
			id SERIAL PRIMARY KEY,
			email VARCHAR(255) UNIQUE NOT NULL,
			subscribed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS announcements (
			id SERIAL PRIMARY KEY,
			title TEXT NOT NULL,
			message TEXT NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS activity_logs (
			id SERIAL PRIMARY KEY,
			admin_id INT,
			action TEXT,
			target TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS hero_slides (
			id SERIAL PRIMARY KEY,
			title VARCHAR(255),
			subtitle TEXT,
			image_url TEXT NOT NULL,
			button_text VARCHAR(50) DEFAULT 'Shop Now',
			button_link VARCHAR(255) DEFAULT '/products',
			order_index INTEGER DEFAULT 0,
			is_active BOOLEAN DEFAULT true,
			created_at TIMESTAMP WITHOUT TIME ZONE DEFAULT now(),
			updated_at TIMESTAMP WITHOUT TIME ZONE DEFAULT now()
		)`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize public content schema: %w", err)
		}
	}

	var slideCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM hero_slides`).Scan(&slideCount); err != nil {
		return fmt.Errorf("count default hero slides: %w", err)
	}
	if slideCount != 0 {
		return nil
	}
	for _, slide := range defaultHeroSlides {
		if _, err := db.ExecContext(ctx, `INSERT INTO hero_slides
			(title, subtitle, image_url, button_text, button_link, order_index, is_active)
			VALUES ($1, $2, $3, $4, $5, $6, true)`,
			slide.Title, slide.Subtitle, slide.ImageURL, slide.ButtonText, slide.ButtonLink, slide.OrderIndex,
		); err != nil {
			return fmt.Errorf("seed default hero slides: %w", err)
		}
	}
	return nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/newsletter/subscribe", wrap(s.limiters.Newsletter, http.HandlerFunc(s.subscribe)))
	mux.Handle("GET /api/newsletter/subscribers", wrap(s.verifyAdmin, http.HandlerFunc(s.subscribers)))
	mux.Handle("POST /api/newsletter/send", wrap(s.verifyAdmin, wrap(s.limiters.AdminAction, http.HandlerFunc(s.sendAnnouncement))))
	mux.HandleFunc("GET /api/hero/active", s.activeHeroSlides)

	s.registerSupportRoutes(mux, s.verifyAdmin, s.limiters)
}

func wrap(middleware Middleware, next http.Handler) http.Handler {
	if middleware == nil {
		return next
	}
	return middleware(next)
}

func (s *Service) subscribe(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Email == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email is required"})
		return
	}
	if !newsletterEmailPattern.MatchString(request.Email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"message": "Invalid email format. Please provide a valid email with a proper domain (e.g., user@example.com).",
		})
		return
	}

	result, err := s.db.ExecContext(r.Context(),
		`INSERT INTO newsletter_subscribers (email) VALUES ($1) ON CONFLICT (email) DO NOTHING`,
		request.Email,
	)
	if err != nil {
		log.Printf("newsletter subscription error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Internal server error", "details": err.Error(),
			"hint": "Check if newsletter_subscribers table exists or has correct permissions",
		})
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Subscribed successfully!", "alreadySubscribed": affected == 0,
	})
}

func (s *Service) subscribers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT * FROM newsletter_subscribers ORDER BY subscribed_at DESC`)
	if err != nil {
		log.Printf("get subscribers error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	defer rows.Close()
	subscribers, err := scanRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, subscribers)
}

type emailFailure struct {
	Email string `json:"email"`
	Error string `json:"error"`
}

func (s *Service) sendAnnouncement(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Title   string `json:"title"`
		Message string `json:"message"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Title == "" || request.Message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Title and message are required"})
		return
	}

	if _, err := s.db.ExecContext(r.Context(), `INSERT INTO announcements (title, message) VALUES ($1, $2)`,
		request.Title, request.Message); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error", "details": err.Error()})
		return
	}
	var adminID any
	if claims, ok := auth.ClaimsFromRequest(r); ok {
		adminID = claims["id"]
	}
	if _, err := s.db.ExecContext(r.Context(),
		`INSERT INTO activity_logs (admin_id, action, target) VALUES ($1, $2, $3)`,
		adminID, "Sent Newsletter", "newsletter",
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error", "details": err.Error()})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT email FROM newsletter_subscribers`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error", "details": err.Error()})
		return
	}
	var emails []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			_ = rows.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error", "details": err.Error()})
			return
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error", "details": err.Error()})
		return
	}
	_ = rows.Close()
	if len(emails) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"message": "No subscribers to send to.", "sent": 0, "failed": 0})
		return
	}

	failures := make([]emailFailure, 0)
	sent := 0
	for _, email := range emails {
		if err := s.wait(r.Context(), 500*time.Millisecond); err != nil {
			failures = append(failures, emailFailure{Email: email, Error: err.Error()})
			continue
		}
		if s.email == nil {
			failures = append(failures, emailFailure{Email: email, Error: "email sender is not configured"})
			continue
		}
		err := s.email.Send(r.Context(), auth.Email{
			From:    "Nyle Store <onboarding@resend.dev>",
			To:      email,
			Subject: request.Title,
			HTML:    announcementHTML(request.Title, request.Message),
		})
		if err != nil {
			log.Printf("newsletter delivery failed for %s: %v", email, err)
			failures = append(failures, emailFailure{Email: email, Error: err.Error()})
			continue
		}
		sent++
	}
	failed := len(failures)
	message := fmt.Sprintf("Newsletter sent to all %d subscriber(s)!", sent)
	if failed > 0 {
		message = fmt.Sprintf("Sent to %d subscriber(s), %d failed.", sent, failed)
	}
	response := map[string]any{"message": message, "sent": sent, "failed": failed, "errors": failures}
	if sent == 0 && failed > 0 {
		firstError := failures[0].Error
		response["message"] = "All emails failed to send. Error: " + firstError
		writeJSON(w, http.StatusInternalServerError, response)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func announcementHTML(title, message string) string {
	return `<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto; padding: 24px; background: #f9fafb; border-radius: 12px;">
<h1 style="color: #1d4ed8; margin-bottom: 12px;">` + title + `</h1>
<div style="color: #374151; font-size: 15px; line-height: 1.6;">` + message + `</div>
<hr style="margin: 24px 0; border: none; border-top: 1px solid #e5e7eb;" />
<p style="font-size: 0.85rem; color: #9ca3af;">— Team Nyle Store &middot; You're receiving this because you subscribed at nyle-luxe.vercel.app</p>
</div>`
}

func (s *Service) activeHeroSlides(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT * FROM hero_slides WHERE is_active = true ORDER BY order_index ASC, created_at DESC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	slides, err := scanRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, slides)
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		entry := make(map[string]any, len(columns))
		for i, column := range columns {
			entry[column] = normalizeDBValue(values[i])
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func normalizeDBValue(value any) any {
	switch typed := value.(type) {
	case []byte:
		return string(typed)
	default:
		return value
	}
}

func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	case json.Number:
		return typed != "0"
	default:
		return true
	}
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
	_ = json.NewEncoder(w).Encode(body)
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
