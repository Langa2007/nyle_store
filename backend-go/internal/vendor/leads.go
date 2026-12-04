package vendor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

const (
	defaultSellerFrontendURL = "https://nyle-luxe.vercel.app"
	defaultLeadEmailFrom     = "Nyle Store <onboarding@resend.dev>"
)

type LeadService struct {
	db                *sql.DB
	adminAuth         Middleware
	email             auth.EmailSender
	sellerFrontendURL string
	emailFrom         string
}

type leadSubmission struct {
	FullName      *string `json:"full_name"`
	BusinessName  *string `json:"business_name"`
	Email         *string `json:"email"`
	BusinessEmail *string `json:"business_email"`
	Phone         *string `json:"phone"`
	BusinessPhone *string `json:"business_phone"`
	Location      *string `json:"location"`
	Type          *string `json:"type"`
}

var signupLinkEmailTemplate = template.Must(template.New("vendor-lead-signup").Parse(`
<h2>Complete your Nyle seller onboarding</h2>
<p>Hello {{.RecipientName}},</p>
<p>Use the link below to continue your seller onboarding:</p>
<p><a href="{{.SignupLink}}">{{.SignupLink}}</a></p>
<p>If you did not request this, you can ignore this email.</p>
`))

func NewLeadService(
	db *sql.DB,
	adminAuth Middleware,
	email auth.EmailSender,
	sellerFrontendURL string,
	emailFrom string,
) (*LeadService, error) {
	if db == nil {
		return nil, errors.New("vendor lead database is required")
	}
	if adminAuth == nil {
		return nil, errors.New("vendor lead administrator authentication is required")
	}
	if email == nil {
		return nil, errors.New("vendor lead email sender is required")
	}
	if strings.TrimSpace(sellerFrontendURL) == "" {
		sellerFrontendURL = defaultSellerFrontendURL
	}
	if strings.TrimSpace(emailFrom) == "" {
		emailFrom = defaultLeadEmailFrom
	}
	return &LeadService{
		db:                db,
		adminAuth:         adminAuth,
		email:             email,
		sellerFrontendURL: strings.TrimRight(sellerFrontendURL, "/"),
		emailFrom:         emailFrom,
	}, nil
}

func (s *LeadService) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/vendor-leads/submit", s.submitLead)
	mux.Handle("GET /api/vendor-leads", s.adminAuth(http.HandlerFunc(s.listLeads)))
	mux.Handle("GET /api/vendor-leads/{$}", s.adminAuth(http.HandlerFunc(s.listLeads)))
	mux.Handle("PATCH /api/vendor-leads/{id}", s.adminAuth(http.HandlerFunc(s.updateLeadStatus)))
	mux.Handle("POST /api/vendor-leads/{id}/send-link", s.adminAuth(http.HandlerFunc(s.sendSignupLink)))
}

func (s *LeadService) submitLead(w http.ResponseWriter, r *http.Request) {
	var input leadSubmission
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			writeLeadJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
			return
		}
	}
	if input.Email == nil || *input.Email == "" || input.Phone == nil || *input.Phone == "" {
		writeLeadJSON(w, http.StatusBadRequest, map[string]string{"message": "Email and phone are required"})
		return
	}
	leadType := "kenyan"
	if input.Type != nil && *input.Type != "" {
		leadType = *input.Type
	}
	rows, err := s.db.QueryContext(r.Context(), `
		INSERT INTO vendor_leads (
			full_name, business_name, email, business_email,
			phone, business_phone, location, type
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING *
	`,
		input.FullName,
		input.BusinessName,
		*input.Email,
		input.BusinessEmail,
		*input.Phone,
		input.BusinessPhone,
		input.Location,
		leadType,
	)
	if err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while submitting interest"})
		return
	}
	defer rows.Close()
	if !rows.Next() {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while submitting interest"})
		return
	}
	lead, err := scanLeadRow(rows)
	if err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error while submitting interest"})
		return
	}
	writeLeadJSON(w, http.StatusCreated, map[string]any{
		"message": "Interest captured successfully! Our team will contact you soon.",
		"lead":    lead,
	})
}

func (s *LeadService) listLeads(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT * FROM vendor_leads ORDER BY created_at DESC")
	if err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch leads"})
		return
	}
	defer rows.Close()
	leads := make([]map[string]any, 0)
	for rows.Next() {
		lead, err := scanLeadRow(rows)
		if err != nil {
			writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch leads"})
			return
		}
		leads = append(leads, lead)
	}
	if err := rows.Err(); err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch leads"})
		return
	}
	writeLeadJSON(w, http.StatusOK, map[string]any{"leads": leads})
}

func (s *LeadService) updateLeadStatus(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status *string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeLeadJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}
	_, err := s.db.ExecContext(r.Context(),
		"UPDATE vendor_leads SET status = $1 WHERE id = $2",
		input.Status, r.PathValue("id"),
	)
	if err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to update lead status"})
		return
	}
	writeLeadJSON(w, http.StatusOK, map[string]string{"message": "Lead status updated"})
}

func (s *LeadService) sendSignupLink(w http.ResponseWriter, r *http.Request) {
	var lead struct {
		ID       int64
		FullName sql.NullString
		Email    string
		Type     sql.NullString
		Status   sql.NullString
	}
	err := s.db.QueryRowContext(r.Context(),
		"SELECT id, full_name, email, type, status FROM vendor_leads WHERE id = $1",
		r.PathValue("id"),
	).Scan(&lead.ID, &lead.FullName, &lead.Email, &lead.Type, &lead.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeLeadJSON(w, http.StatusNotFound, map[string]string{"message": "Lead not found"})
		return
	}
	if err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to send signup link"})
		return
	}
	if lead.Status.String != "contacted" {
		writeLeadJSON(w, http.StatusBadRequest, map[string]string{
			"message": "Lead must be marked as contacted before sending signup link",
		})
		return
	}

	suffix := "/vendor/kenyansellers"
	if lead.Type.String == "overseas" {
		suffix = "/vendor/overseas-sellers"
	}
	signupLink := s.sellerFrontendURL + suffix
	recipientName := "there"
	if lead.FullName.Valid && lead.FullName.String != "" {
		recipientName = lead.FullName.String
	}
	var htmlBody strings.Builder
	if err := signupLinkEmailTemplate.Execute(&htmlBody, struct {
		RecipientName string
		SignupLink    string
	}{RecipientName: recipientName, SignupLink: signupLink}); err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to send signup link"})
		return
	}
	if err := s.email.Send(r.Context(), auth.Email{
		From:    s.emailFrom,
		To:      lead.Email,
		Subject: "Your Nyle seller signup link",
		HTML:    htmlBody.String(),
	}); err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to send signup link"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE vendor_leads SET status = 'link_sent' WHERE id = $1",
		r.PathValue("id"),
	); err != nil {
		writeLeadJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to send signup link"})
		return
	}
	writeLeadJSON(w, http.StatusOK, map[string]string{
		"message": "Signup link sent successfully",
		"link":    signupLink,
	})
}

func scanLeadRow(rows *sql.Rows) (map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("read vendor lead columns: %w", err)
	}
	values := make([]any, len(columns))
	destinations := make([]any, len(columns))
	for i := range values {
		destinations[i] = &values[i]
	}
	if err := rows.Scan(destinations...); err != nil {
		return nil, fmt.Errorf("scan vendor lead: %w", err)
	}
	lead := make(map[string]any, len(columns))
	for i, column := range columns {
		if raw, ok := values[i].([]byte); ok {
			lead[column] = string(raw)
			continue
		}
		lead[column] = values[i]
	}
	return lead, nil
}

func writeLeadJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
