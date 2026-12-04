package vendor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

const partnerEmailFrom = "Nyle Partnerships <partnerships@resend.dev>"

type PartnerService struct {
	db        *sql.DB
	adminAuth Middleware
	email     auth.EmailSender
}

var partnerApplicationEmailTemplate = template.Must(template.New("partner-application").Parse(`
<h2>Welcome to Nyle Partnerships</h2>
<p>Application received for <strong>{{.OrganizationName}}</strong>.</p>
<p>Dear <strong>{{.FullName}}</strong>,</p>
<p>We received your application for the {{.PartnershipTier}} partnership tier. Our partnerships team will review it and contact you.</p>
<p>Regards,<br/>Nyle Partnerships Team</p>
`))

var partnerStatusEmailTemplate = template.Must(template.New("partner-status").Parse(`
<h2>{{.Heading}}</h2>
<p>Hello {{.FullName}},</p>
<p>{{.Message}}</p>
{{if .TerminationReason}}<p><strong>Reason:</strong> {{.TerminationReason}}</p>{{end}}
{{if .TerminationDeadline}}<p>Please respond by <strong>{{.TerminationDeadline}}</strong>.</p>{{end}}
<p>Regards,<br/>Nyle Partnerships Team</p>
`))

func NewPartnerService(db *sql.DB, adminAuth Middleware, email auth.EmailSender) (*PartnerService, error) {
	if db == nil {
		return nil, errors.New("partner application database is required")
	}
	if adminAuth == nil {
		return nil, errors.New("partner application administrator authentication is required")
	}
	if email == nil {
		return nil, errors.New("partner application email sender is required")
	}
	return &PartnerService{db: db, adminAuth: adminAuth, email: email}, nil
}

func (s *PartnerService) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/partners/apply", s.apply)
	mux.HandleFunc("POST /api/partners/apply/{$}", s.apply)
	mux.Handle("GET /api/partners/applications", s.adminAuth(http.HandlerFunc(s.listApplications)))
	mux.Handle("GET /api/partners/applications/{$}", s.adminAuth(http.HandlerFunc(s.listApplications)))
	mux.Handle("PUT /api/partners/applications/{id}/contacted", s.adminAuth(http.HandlerFunc(s.markContacted)))
	mux.Handle("PUT /api/partners/applications/{id}/status", s.adminAuth(http.HandlerFunc(s.updateStatus)))
}

func (s *PartnerService) apply(w http.ResponseWriter, r *http.Request) {
	input, err := decodePartnerInput(r)
	if err != nil {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Required fields are missing.",
		})
		return
	}
	if !partnerTruthy(input["organizationName"]) ||
		!partnerTruthy(input["email"]) ||
		!partnerTruthy(input["fullName"]) {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Required fields are missing.",
		})
		return
	}

	values := []any{
		partnerDBValue(input["partnerType"]),
		partnerDBValue(input["partnershipTier"]),
		partnerDBValue(input["organizationName"]),
		partnerDBValue(input["registrationNumber"]),
		partnerDBValue(input["yearEstablished"]),
		partnerDBValue(input["businessSize"]),
		partnerDBValue(input["website"]),
		partnerDBValue(input["linkedin"]),
		partnerDBValue(input["fullName"]),
		partnerDBValue(input["jobTitle"]),
		partnerDBValue(input["email"]),
		partnerDBValue(input["phone"]),
		partnerDBValue(input["alternativePhone"]),
		partnerDBValue(input["country"]),
		partnerDBValue(input["city"]),
		partnerDBValue(input["address"]),
		partnerDBValue(input["description"]),
		partnerJSONValue(input["services"]),
		partnerJSONValue(input["targetMarkets"]),
		partnerDBValue(input["keyClients"]),
		partnerDBValue(input["annualRevenue"]),
		partnerJSONValue(input["countriesOfOperation"]),
		partnerDBValue(input["partnershipGoals"]),
		partnerDBValue(input["expectedVolume"]),
		partnerDBValue(input["integrationTimeline"]),
		partnerDBValue(input["additionalInfo"]),
	}
	rows, err := s.db.QueryContext(r.Context(), `
		INSERT INTO partner_applications (
			partner_type, partnership_tier, organization_name, registration_number,
			year_established, business_size, website, linkedin,
			full_name, job_title, email, phone, alternative_phone,
			country, city, address, description, services,
			target_markets, key_clients, annual_revenue, countries_of_operation,
			partnership_goals, expected_volume, integration_timeline, additional_info
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
			$14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26
		) RETURNING *
	`, values...)
	if err != nil {
		log.Printf("partner application insert failed: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Internal server error. Please try again later.",
		})
		return
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			log.Printf("partner application insert result failed: %v", err)
		}
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Internal server error. Please try again later.",
		})
		return
	}
	application, err := scanPartnerRow(rows)
	if err != nil {
		log.Printf("partner application insert result failed: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Internal server error. Please try again later.",
		})
		return
	}

	tier := "Standard"
	if value, ok := input["partnershipTier"].(string); ok && value != "" {
		tier = strings.ToUpper(value[:1]) + value[1:]
	}
	if err := s.sendApplicationEmail(r.Context(), input, tier); err != nil {
		// The legacy email service reports provider errors without failing the
		// already-persisted application submission.
		log.Printf("partner application confirmation email failed: %v", err)
	}
	writePartnerJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": "Application submitted successfully.",
		"data":    application,
	})
}

func (s *PartnerService) sendApplicationEmail(ctx context.Context, input map[string]any, tier string) error {
	var body strings.Builder
	if err := partnerApplicationEmailTemplate.Execute(&body, struct {
		OrganizationName any
		FullName         any
		PartnershipTier  string
	}{
		OrganizationName: input["organizationName"],
		FullName:         input["fullName"],
		PartnershipTier:  tier,
	}); err != nil {
		return fmt.Errorf("render partner application email: %w", err)
	}
	return s.email.Send(ctx, auth.Email{
		From:    partnerEmailFrom,
		To:      partnerText(input["email"]),
		Subject: "Partnership Application Received - " + partnerText(input["organizationName"]),
		HTML:    body.String(),
	})
}

func (s *PartnerService) listApplications(w http.ResponseWriter, r *http.Request) {
	if _, err := s.db.ExecContext(r.Context(), `
		UPDATE partner_applications
		SET status = 'terminated',
		    terminated_at = COALESCE(terminated_at, NOW())
		WHERE status = 'termination_notice'
		  AND termination_deadline IS NOT NULL
		  AND termination_deadline <= NOW()
	`); err != nil {
		log.Printf("finalize expired partner terminations: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Failed to fetch applications.",
		})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), "SELECT * FROM partner_applications ORDER BY created_at DESC")
	if err != nil {
		log.Printf("fetch partner applications: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Failed to fetch applications.",
		})
		return
	}
	defer rows.Close()
	applications := make([]map[string]any, 0)
	for rows.Next() {
		application, err := scanPartnerRow(rows)
		if err != nil {
			log.Printf("scan partner application: %v", err)
			writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
				"success": false,
				"message": "Failed to fetch applications.",
			})
			return
		}
		applications = append(applications, application)
	}
	if err := rows.Err(); err != nil {
		log.Printf("iterate partner applications: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Failed to fetch applications.",
		})
		return
	}
	writePartnerJSON(w, http.StatusOK, map[string]any{"success": true, "data": applications})
}

func (s *PartnerService) markContacted(w http.ResponseWriter, r *http.Request) {
	adminID, _ := auth.UserIDFromRequest(r)
	application, err := s.queryPartnerRow(r,
		`UPDATE partner_applications
		 SET contacted_at = COALESCE(contacted_at, NOW()),
		     contacted_by = COALESCE(contacted_by, $2)
		 WHERE id = $1
		 RETURNING *`,
		r.PathValue("id"), adminID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		writePartnerJSON(w, http.StatusNotFound, map[string]any{
			"success": false,
			"message": "Application not found.",
		})
		return
	}
	if err != nil {
		log.Printf("mark partner application contacted: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"message": "Failed to mark as contacted.",
		})
		return
	}
	writePartnerJSON(w, http.StatusOK, map[string]any{"success": true, "data": application})
}

func (s *PartnerService) updateStatus(w http.ResponseWriter, r *http.Request) {
	input, err := decodePartnerInput(r)
	if err != nil {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Status is required."})
		return
	}
	status, _ := input["status"].(string)
	if !partnerTruthy(status) {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Status is required."})
		return
	}
	switch status {
	case "pending", "approved", "rejected", "termination_notice", "terminated":
	default:
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "Invalid status value."})
		return
	}

	existing, err := s.queryPartnerRow(r, "SELECT * FROM partner_applications WHERE id = $1", r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writePartnerJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "Application not found."})
		return
	}
	if err != nil {
		log.Printf("read partner application before status update: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to update status."})
		return
	}
	if requiresPartnerContact(status) && existing["contacted_at"] == nil {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Application must be marked as contacted before this action.",
		})
		return
	}
	terminationReason := input["terminationReason"]
	if status == "termination_notice" && !partnerTruthy(terminationReason) {
		writePartnerJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "Termination reason is required.",
		})
		return
	}

	var query string
	var args []any
	if status == "termination_notice" {
		query = `UPDATE partner_applications
			SET status = $1,
			    termination_reason = $2,
			    termination_notice_sent_at = NOW(),
			    termination_deadline = NOW() + INTERVAL '14 days',
			    terminated_at = NULL
			WHERE id = $3
			RETURNING *`
		args = []any{status, partnerDBValue(terminationReason), r.PathValue("id")}
	} else if status == "terminated" {
		query = `UPDATE partner_applications
			SET status = $1, terminated_at = NOW()
			WHERE id = $2
			RETURNING *`
		args = []any{status, r.PathValue("id")}
	} else {
		query = `UPDATE partner_applications
			SET status = $1,
			    termination_reason = NULL,
			    termination_notice_sent_at = NULL,
			    termination_deadline = NULL,
			    terminated_at = NULL
			WHERE id = $2
			RETURNING *`
		args = []any{status, r.PathValue("id")}
	}
	updated, err := s.queryPartnerRow(r, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		writePartnerJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "Application not found."})
		return
	}
	if err != nil {
		log.Printf("update partner application status: %v", err)
		writePartnerJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Failed to update status."})
		return
	}
	if updated["email"] != nil && requiresPartnerEmail(status) {
		s.sendStatusEmailAsync(updated, status)
	}
	writePartnerJSON(w, http.StatusOK, map[string]any{"success": true, "data": updated})
}

func (s *PartnerService) queryPartnerRow(r *http.Request, query string, args ...any) (map[string]any, error) {
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	return scanPartnerRow(rows)
}

func (s *PartnerService) sendStatusEmailAsync(application map[string]any, status string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	go func() {
		defer cancel()
		fullName := partnerText(application["full_name"])
		if fullName == "" {
			fullName = "Partner"
		}
		organization := partnerText(application["organization_name"])
		if organization == "" {
			organization = "your organization"
		}
		message, heading := "", ""
		switch status {
		case "approved":
			heading = "Your partnership is approved"
			message = "The partnership application for " + organization + " has been approved. Our team will contact you with onboarding steps."
		case "rejected":
			heading = "Partnership application update"
			message = "We are unable to proceed with the partnership application for " + organization + " at this time."
		case "termination_notice":
			heading = "Partnership termination notice"
			message = "We intend to terminate the partnership with " + organization + ". You have 14 days to respond."
		}
		var body strings.Builder
		err := partnerStatusEmailTemplate.Execute(&body, struct {
			Heading             string
			FullName            string
			Message             string
			TerminationReason   any
			TerminationDeadline string
		}{
			Heading:             heading,
			FullName:            fullName,
			Message:             message,
			TerminationReason:   application["termination_reason"],
			TerminationDeadline: partnerDate(application["termination_deadline"]),
		})
		if err == nil {
			err = s.email.Send(ctx, auth.Email{
				From:    partnerEmailFrom,
				To:      partnerText(application["email"]),
				Subject: partnerStatusSubject(status, organization),
				HTML:    body.String(),
			})
		}
		if err != nil {
			log.Printf("partner status email failed: %v", err)
		}
	}()
}

func partnerStatusSubject(status, organization string) string {
	switch status {
	case "approved":
		return "Partnership Approved - " + organization
	case "rejected":
		return "Partnership Application Update - " + organization
	case "termination_notice":
		return "Termination Notice - Partnership with " + organization
	default:
		return "Partnership Status Update - " + organization
	}
}

func requiresPartnerContact(status string) bool {
	return status == "approved" || status == "rejected" || status == "termination_notice"
}

func requiresPartnerEmail(status string) bool {
	return status == "approved" || status == "rejected" || status == "termination_notice"
}

func decodePartnerInput(r *http.Request) (map[string]any, error) {
	input := make(map[string]any)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return input, nil
}

func partnerTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0
	case json.Number:
		return typed != "0"
	default:
		return true
	}
}

func partnerDBValue(value any) any {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64, json.Number:
		return fmt.Sprint(typed)
	case map[string]any, []any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		return string(encoded)
	default:
		return fmt.Sprint(typed)
	}
}

func partnerJSONValue(value any) string {
	if !partnerTruthy(value) {
		return "[]"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func partnerText(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func partnerDate(value any) string {
	switch typed := value.(type) {
	case time.Time:
		return typed.Format(time.DateOnly)
	case string:
		return typed
	default:
		return ""
	}
}

func scanPartnerRow(rows *sql.Rows) (map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("read partner application columns: %w", err)
	}
	values := make([]any, len(columns))
	destinations := make([]any, len(columns))
	for i := range values {
		destinations[i] = &values[i]
	}
	if err := rows.Scan(destinations...); err != nil {
		return nil, fmt.Errorf("scan partner application: %w", err)
	}
	application := make(map[string]any, len(columns))
	for i, column := range columns {
		value := values[i]
		if value == nil {
			application[column] = nil
			continue
		}
		if raw, ok := value.([]byte); ok {
			if isPartnerJSONColumn(column) {
				application[column] = json.RawMessage(append([]byte(nil), raw...))
			} else {
				application[column] = string(raw)
			}
			continue
		}
		if text, ok := value.(string); ok && isPartnerJSONColumn(column) {
			application[column] = json.RawMessage(text)
			continue
		}
		application[column] = value
	}
	return application, nil
}

func isPartnerJSONColumn(column string) bool {
	switch column {
	case "services", "target_markets", "countries_of_operation":
		return true
	default:
		return false
	}
}

func writePartnerJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
