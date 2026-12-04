package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
)

type Middleware func(http.Handler) http.Handler

type NotificationService struct {
	db        *sql.DB
	authorize Middleware
}

func NewNotificationService(db *sql.DB, authorize Middleware) (*NotificationService, error) {
	if db == nil {
		return nil, errors.New("admin notification database is required")
	}
	if authorize == nil {
		return nil, errors.New("admin notification authorization is required")
	}
	return &NotificationService{db: db, authorize: authorize}, nil
}

func (s *NotificationService) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/admin/notifications/summary",
		s.authorize(http.HandlerFunc(s.summary)))
}

func (s *NotificationService) summary(w http.ResponseWriter, r *http.Request) {
	var pendingVendors, pendingPartners, pendingOrders int64
	var openSupportMessages, openReportedIssues, pendingReviews int64
	err := s.db.QueryRowContext(r.Context(), `
		SELECT
			(SELECT COUNT(*) FROM vendors WHERE status = 'pending'),
			(SELECT COUNT(*) FROM partner_applications
				WHERE status = 'pending' OR status = 'termination_notice'),
			(SELECT COUNT(*) FROM orders WHERE status = 'pending'),
			(SELECT COUNT(*) FROM support_messages WHERE status = 'open'),
			(SELECT COUNT(*) FROM reported_issues WHERE status = 'open'),
			(SELECT COUNT(*) FROM store_reviews WHERE status = 'pending')
	`).Scan(
		&pendingVendors,
		&pendingPartners,
		&pendingOrders,
		&openSupportMessages,
		&openReportedIssues,
		&pendingReviews,
	)
	if err != nil {
		log.Printf("fetch admin notifications summary: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Failed to fetch admin notifications summary",
		})
		return
	}

	details := map[string]int64{
		"pendingVendors":      pendingVendors,
		"pendingPartners":     pendingPartners,
		"pendingOrders":       pendingOrders,
		"openSupportMessages": openSupportMessages,
		"openReportedIssues":  openReportedIssues,
		"pendingReviews":      pendingReviews,
	}
	total := pendingVendors + pendingPartners + pendingOrders +
		openSupportMessages + openReportedIssues + pendingReviews
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"total":   total,
		"details": details,
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("encode admin notification response: %v", err)
	}
}
