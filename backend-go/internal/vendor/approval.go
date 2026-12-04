package vendor

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type ApprovalLimiters struct {
	Search     Middleware
	AdminWrite Middleware
}

type ApprovalService struct {
	db                *sql.DB
	adminAuth         Middleware
	search            Middleware
	adminWrite        Middleware
	email             auth.EmailSender
	sellerFrontendURL string
}

type pendingVendor struct {
	ID          any     `json:"id"`
	LegalName   *string `json:"legal_name"`
	CompanyName *string `json:"company_name"`
	Email       *string `json:"email"`
	Status      *string `json:"status"`
	IsVerified  *bool   `json:"is_verified"`
}

var vendorApprovalEmailTemplate = template.Must(template.New("vendor-approval").Parse(
	`<h2>{{.Heading}}</h2><p>{{.Message}}</p>{{if .Followup}}<p>{{.Followup}}</p>{{end}}{{if .LoginURL}}<p><a href="{{.LoginURL}}">Login Here</a></p>{{end}}`,
))

func NewApprovalService(
	db *sql.DB,
	adminAuth Middleware,
	limiters ApprovalLimiters,
	email auth.EmailSender,
	sellerFrontendURL string,
) (*ApprovalService, error) {
	if db == nil {
		return nil, errors.New("vendor approval database is required")
	}
	if adminAuth == nil {
		return nil, errors.New("vendor approval administrator authentication is required")
	}
	if email == nil {
		return nil, errors.New("vendor approval email sender is required")
	}
	if strings.TrimSpace(sellerFrontendURL) == "" {
		sellerFrontendURL = defaultSellerFrontendURL
	}
	return &ApprovalService{
		db:                db,
		adminAuth:         adminAuth,
		search:            limiters.Search,
		adminWrite:        limiters.AdminWrite,
		email:             email,
		sellerFrontendURL: strings.TrimRight(sellerFrontendURL, "/"),
	}, nil
}

func (s *ApprovalService) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/vendors/pending", s.adminAuth(s.withLimiter(s.search, http.HandlerFunc(s.listPendingVendors))))
	mux.Handle("PUT /api/vendors/{id}/approve", s.adminAuth(s.withLimiter(s.adminWrite, http.HandlerFunc(s.approveVendor))))
	mux.Handle("PUT /api/vendors/{id}/reject", s.adminAuth(s.withLimiter(s.adminWrite, http.HandlerFunc(s.rejectVendor))))
}

func (s *ApprovalService) withLimiter(middleware Middleware, next http.Handler) http.Handler {
	if middleware == nil {
		return next
	}
	return middleware(next)
}

func (s *ApprovalService) listPendingVendors(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		"SELECT id, legal_name, company_name, email, status, is_verified FROM vendors WHERE status = 'pending'")
	if err != nil {
		log.Printf("fetch pending vendors: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Error fetching pending vendors"})
		return
	}
	defer rows.Close()

	vendors := make([]pendingVendor, 0)
	for rows.Next() {
		var vendor pendingVendor
		var legalName, companyName, email, status sql.NullString
		var isVerified sql.NullBool
		if err := rows.Scan(&vendor.ID, &legalName, &companyName, &email, &status, &isVerified); err != nil {
			log.Printf("scan pending vendor: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Error fetching pending vendors"})
			return
		}
		vendor.LegalName = nullableString(legalName)
		vendor.CompanyName = nullableString(companyName)
		vendor.Email = nullableString(email)
		vendor.Status = nullableString(status)
		vendor.IsVerified = nullableBool(isVerified)
		vendors = append(vendors, vendor)
	}
	if err := rows.Err(); err != nil {
		log.Printf("iterate pending vendors: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Error fetching pending vendors"})
		return
	}
	writeJSON(w, http.StatusOK, vendors)
}

func (s *ApprovalService) approveVendor(w http.ResponseWriter, r *http.Request) {
	s.updateVendorStatus(w, r, "approved")
}

func (s *ApprovalService) rejectVendor(w http.ResponseWriter, r *http.Request) {
	s.updateVendorStatus(w, r, "rejected")
}

func (s *ApprovalService) updateVendorStatus(w http.ResponseWriter, r *http.Request, state string) {
	var email sql.NullString
	err := s.db.QueryRowContext(r.Context(),
		"UPDATE vendors SET status = '"+state+"' WHERE id = $1 RETURNING email",
		r.PathValue("id"),
	).Scan(&email)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("update vendor status to %s: %v", state, err)
		message := "Error approving vendor"
		if state == "rejected" {
			message = "Error rejecting vendor"
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": message})
		return
	}

	if email.Valid && email.String != "" {
		s.sendVendorStatusEmail(r.Context(), email.String, state)
	}
	message := "Vendor approved and email sent"
	if state == "rejected" {
		message = "Vendor rejected and email sent"
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": message})
}

func (s *ApprovalService) sendVendorStatusEmail(ctx context.Context, address, state string) {
	content := struct {
		Heading  string
		Message  string
		Followup string
		LoginURL string
	}{}
	subject := "Nyle Store Vendor Application Update"
	if state == "approved" {
		content.Heading = "Congratulations!"
		content.Message = "Your vendor account has been approved. You can now log in to your Nyle Store vendor dashboard and start listing products."
		content.LoginURL = s.sellerFrontendURL + "/vendor/login"
		subject = "Your Nyle Store Vendor Account Has Been Approved "
	} else {
		content.Heading = "Application Review Complete"
		content.Message = "We regret to inform you that your vendor application was not approved at this time."
		content.Followup = "If you believe this was an error, you may contact our support team for further assistance."
	}

	var body strings.Builder
	if err := vendorApprovalEmailTemplate.Execute(&body, content); err != nil {
		log.Printf("render vendor status email: %v", err)
		return
	}
	emailCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := s.email.Send(emailCtx, auth.Email{
		From:    defaultLeadEmailFrom,
		To:      address,
		Subject: subject,
		HTML:    body.String(),
	})
	if err != nil {
		// The Express route logs delivery failures but returns its normal status response.
		log.Printf("send vendor status email to %s (%s): %v", address, state, err)
	}
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	return &value.Bool
}
