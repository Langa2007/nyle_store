package vendor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type vendorApplication struct {
	Name    string  `json:"name"`
	Email   string  `json:"email"`
	Phone   *string `json:"phone"`
	Address *string `json:"address"`
}

func (s *Service) applyForVendor(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var input vendorApplication
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		INSERT INTO vendors (legal_name, company_name, email, phone, address, status)
		VALUES ($1, $1, $2, $3, $4, 'pending')
		RETURNING id, legal_name AS name, email, phone, address, status, created_at`,
		input.Name, input.Email, input.Phone, input.Address)
	if err != nil {
		log.Printf("create vendor application: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unable to submit vendor application"})
		return
	}
	vendors, err := collectVendorRows(rows)
	if err != nil {
		log.Printf("read created vendor application: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to submit vendor application"})
		return
	}
	if len(vendors) == 0 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Unable to submit vendor application"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"vendor":  vendors[0],
		"message": "Application received. Awaiting approval.",
	})
}

func (s *Service) myProfile(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromRequest(r)
	vendorID, hasVendorID := claims["vendor_id"]
	if !ok || !hasVendorID || vendorID == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor session is invalid"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, legal_name AS name, company_name, contact_person, email, phone, address,
			country, business_type, status, is_verified, created_at
		FROM vendors
		WHERE id = $1`, vendorID)
	if err != nil {
		log.Printf("fetch vendor profile: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendor"})
		return
	}
	vendors, err := collectVendorRows(rows)
	if err != nil {
		log.Printf("scan vendor profile: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendor"})
		return
	}
	if len(vendors) == 0 {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, vendors[0])
}

func (s *Service) adminList() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.db.QueryContext(r.Context(), `
			SELECT id, legal_name AS name, company_name, contact_person, email, phone, address,
				country, business_type, status, is_verified, created_at
			FROM vendors
			ORDER BY created_at DESC`)
		if err != nil {
			log.Printf("fetch all vendors: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error":   "Failed to fetch vendors",
				"details": err.Error(),
			})
			return
		}
		vendors, err := collectVendorRows(rows)
		if err != nil {
			log.Printf("scan all vendors: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendors"})
			return
		}
		writeJSON(w, http.StatusOK, vendors)
	})
}

func collectVendorRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	vendors := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		vendor := make(map[string]any, len(columns))
		for i, value := range values {
			if bytes, ok := value.([]byte); ok {
				vendor[columns[i]] = string(bytes)
			} else {
				vendor[columns[i]] = value
			}
		}
		vendors = append(vendors, vendor)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return vendors, nil
}
