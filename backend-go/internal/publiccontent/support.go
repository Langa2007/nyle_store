package publiccontent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

const supportEmailFrom = "Nyle Support <support@resend.dev>"

var issueCategories = map[int]string{
	1: "Website Bug",
	2: "Payment Issue",
	3: "Vendor Problem",
	4: "Delivery Delay",
	5: "Account Access",
	6: "Other",
}

func (s *Service) registerSupportRoutes(mux *http.ServeMux, verifyAdmin Middleware, limiters Limiters) {
	mux.Handle("GET /api/faqs", wrap(limiters.Search, http.HandlerFunc(s.listFAQs)))
	mux.Handle("POST /api/faqs", wrap(verifyAdmin, wrap(limiters.AdminAction, http.HandlerFunc(s.createFAQ))))
	mux.Handle("DELETE /api/faqs/{id}", wrap(verifyAdmin, wrap(limiters.AdminAction, http.HandlerFunc(s.deleteFAQ))))

	mux.Handle("POST /api/support/contact", wrap(limiters.Contact, http.HandlerFunc(s.createSupportMessage)))
	mux.Handle("GET /api/support/messages", wrap(verifyAdmin, http.HandlerFunc(s.listSupportMessages)))
	mux.Handle("PATCH /api/support/messages/{id}/status", wrap(verifyAdmin, http.HandlerFunc(s.updateSupportStatus)))

	// The mounted Express report router aliases these handlers. The separate
	// reportController.js helpers are not mounted by index.js and are not part
	// of the route compatibility surface.
	mux.Handle("POST /api/reports", wrap(limiters.Report, http.HandlerFunc(s.createSupportMessage)))
	mux.Handle("GET /api/reports", wrap(verifyAdmin, http.HandlerFunc(s.listSupportMessages)))
	mux.Handle("PUT /api/reports/{id}/resolve", wrap(verifyAdmin, wrap(limiters.AdminAction, http.HandlerFunc(s.updateSupportStatus))))

	mux.Handle("POST /api/reviews", wrap(limiters.Contact, http.HandlerFunc(s.submitReview)))
	mux.HandleFunc("GET /api/reviews/stats", s.reviewStats)
	mux.HandleFunc("GET /api/reviews/rating-status", s.reviewerRatingStatus)
	mux.Handle("GET /api/reviews/admin/list", wrap(verifyAdmin, http.HandlerFunc(s.listReviews)))
	mux.Handle("PATCH /api/reviews/admin/{id}/status", wrap(verifyAdmin, http.HandlerFunc(s.updateReviewStatus)))
}

func (s *Service) listFAQs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT * FROM faqs ORDER BY order_index ASC, created_at DESC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	defer rows.Close()
	faqs, err := scanRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, faqs)
}

func (s *Service) createFAQ(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Question   string `json:"question"`
		Answer     string `json:"answer"`
		Category   any    `json:"category"`
		OrderIndex any    `json:"order_index"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Question == "" || request.Answer == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "question and answer required"})
		return
	}
	if !supportTruthy(request.Category) {
		request.Category = nil
	}
	if !supportTruthy(request.OrderIndex) {
		request.OrderIndex = 0
	}
	var id any
	err := s.db.QueryRowContext(r.Context(),
		`INSERT INTO faqs (question, answer, category, order_index) VALUES ($1,$2,$3,$4) RETURNING id`,
		request.Question, request.Answer, request.Category, request.OrderIndex,
	).Scan(&id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": normalizeDBValue(id)})
}

func (s *Service) deleteFAQ(w http.ResponseWriter, r *http.Request) {
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM faqs WHERE id = $1`, r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Deleted"})
}

func (s *Service) createSupportMessage(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ReporterName    string `json:"reporter_name"`
		ReporterEmail   string `json:"reporter_email"`
		ReporterPhone   string `json:"reporter_phone"`
		Description     string `json:"description"`
		IssueCategoryID any    `json:"issue_category_id"`
		URL             string `json:"url"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	email := strings.ToLower(request.ReporterEmail)
	categoryID, validCategoryID := parseJSInt(request.IssueCategoryID)
	if email == "" || request.Description == "" || !validCategoryID || categoryID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"message": "Email, description, and issue category are required.",
		})
		return
	}
	title := issueCategories[categoryID]
	if title == "" {
		title = "General Inquiry"
	}

	var count int64
	err := s.db.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM reported_issues WHERE reporter_email = $1 AND created_at > $2`,
		email, time.Now().Add(-time.Hour),
	).Scan(&count)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	if count >= 3 {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"message": "Submission limit exceeded (3 per hour). Please call support for immediate assistance if urgent.",
		})
		return
	}

	var duplicateID any
	err = s.db.QueryRowContext(r.Context(),
		`SELECT id FROM reported_issues WHERE reporter_email = $1 AND issue_category_id = $2 AND status = 'open'`,
		email, categoryID,
	).Scan(&duplicateID)
	if err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{
			"message": fmt.Sprintf(`You already have an open report for "%s". Please wait for resolution before submitting another of the same type.`, title),
		})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}

	var id any
	err = s.db.QueryRowContext(r.Context(), `INSERT INTO reported_issues (
		reporter_name, reporter_email, reporter_phone,
		issue_category_id, issue_title, description,
		url, status
	) VALUES ($1, $2, $3, $4, $5, $6, $7, 'open') RETURNING id`,
		nullableInput(request.ReporterName), email, nullableInput(request.ReporterPhone),
		categoryID, title, request.Description, nullableInput(request.URL),
	).Scan(&id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}

	if s.email != nil {
		displayName := request.ReporterName
		if displayName == "" {
			displayName = "User"
		}
		_ = s.email.Send(r.Context(), auth.Email{
			From: supportEmailFrom, To: email, Subject: "Complaint Received: " + title,
			HTML: fmt.Sprintf(`<h2>We've Received Your Report</h2><p>Hello %s,</p><p>Thank you for bringing this to our attention. We have received your complaint regarding <strong>%s</strong>.</p><p>%s</p><p>Our support team is reviewing your case and will notify you once it is resolved.</p>`,
				html.EscapeString(displayName), html.EscapeString(title), html.EscapeString(request.Description)),
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": "Complaint submitted successfully. A confirmation email has been sent.",
		"id":      normalizeDBValue(id),
	})
}

func (s *Service) listSupportMessages(w http.ResponseWriter, r *http.Request) {
	query := `SELECT * FROM reported_issues`
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if status := r.URL.Query().Get("status"); status != "" {
		args = append(args, status)
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}
	if category := r.URL.Query().Get("category"); category != "" {
		args = append(args, category)
		conditions = append(conditions, fmt.Sprintf("issue_category_id = $%d", len(args)))
	}
	if len(conditions) != 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY created_at DESC"

	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	defer rows.Close()
	issues, err := scanRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, issues)
}

func (s *Service) updateSupportStatus(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ResolutionMessage string `json:"resolution_message"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	var email, name, title sql.NullString
	err := s.db.QueryRowContext(r.Context(),
		`SELECT reporter_email, reporter_name, issue_title FROM reported_issues WHERE id = $1`,
		r.PathValue("id"),
	).Scan(&email, &name, &title)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Issue not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(),
		`UPDATE reported_issues SET status = 'resolved', resolution_message = $1, updated_at = NOW() WHERE id = $2`,
		request.ResolutionMessage, r.PathValue("id"),
	); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	if s.email != nil && email.Valid {
		displayName := name.String
		if displayName == "" {
			displayName = "User"
		}
		_ = s.email.Send(r.Context(), auth.Email{
			From: supportEmailFrom, To: email.String, Subject: "RESOLVED: " + title.String,
			HTML: fmt.Sprintf("<h2>Issue Resolved</h2><p>Hello %s,</p><p>We are pleased to inform you that your reported issue <strong>%s</strong> has been addressed and resolved.</p><p>%s</p><p>Thank you for your patience and for helping us improve Nyle Store.</p>",
				html.EscapeString(displayName), html.EscapeString(title.String), html.EscapeString(request.ResolutionMessage)),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Issue marked as resolved and user notified.",
	})
}

func (s *Service) submitReview(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ReviewerName    string `json:"reviewer_name"`
		ReviewerEmail   string `json:"reviewer_email"`
		FeedbackChanges string `json:"feedback_changes"`
		WouldRecommend  *bool  `json:"would_recommend"`
		GeneralThoughts string `json:"general_thoughts"`
		Rating          any    `json:"rating"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	reviewerEmail := strings.ToLower(strings.TrimSpace(request.ReviewerEmail))
	if request.ReviewerName == "" || reviewerEmail == "" || request.FeedbackChanges == "" ||
		request.WouldRecommend == nil || request.GeneralThoughts == "" || !supportTruthy(request.Rating) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "All fields are required."})
		return
	}
	rating, validRating := parseJSInt(request.Rating)
	if !validRating || rating < 1 || rating > 5 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid rating. Must be between 1 and 5."})
		return
	}

	var existingRating sql.NullInt64
	err := s.db.QueryRowContext(r.Context(), `SELECT rating
		FROM store_reviews
		WHERE LOWER(reviewer_email) = $1 AND rating IS NOT NULL
		ORDER BY created_at ASC LIMIT 1`, reviewerEmail,
	).Scan(&existingRating)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	ratingToStore := any(rating)
	displayRating := rating
	ratingRecorded := true
	if existingRating.Valid {
		ratingToStore = nil
		displayRating = int(existingRating.Int64)
		ratingRecorded = false
	}

	reviewerName := strings.TrimSpace(request.ReviewerName)
	var id any
	err = s.db.QueryRowContext(r.Context(), `INSERT INTO store_reviews (
		reviewer_name, reviewer_email, feedback_changes, would_recommend, general_thoughts, rating, status
	) VALUES ($1, $2, $3, $4, $5, $6, 'pending') RETURNING id`,
		reviewerName, reviewerEmail, request.FeedbackChanges, *request.WouldRecommend,
		request.GeneralThoughts, ratingToStore,
	).Scan(&id)
	if sqlStateCode(err) == "23502" && !ratingRecorded {
		err = s.db.QueryRowContext(r.Context(), `INSERT INTO store_reviews (
			reviewer_name, reviewer_email, feedback_changes, would_recommend, general_thoughts, rating, status
		) VALUES ($1, $2, $3, $4, $5, $6, 'pending') RETURNING id`,
			reviewerName, reviewerEmail, request.FeedbackChanges, *request.WouldRecommend,
			request.GeneralThoughts, displayRating,
		).Scan(&id)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}

	adminRows, err := s.db.QueryContext(r.Context(),
		`SELECT email FROM users WHERE is_admin = true AND email IS NOT NULL`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	adminEmails := make([]string, 0)
	for adminRows.Next() {
		var email string
		if err := adminRows.Scan(&email); err != nil {
			_ = adminRows.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
			return
		}
		adminEmails = append(adminEmails, email)
	}
	if err := adminRows.Err(); err != nil {
		_ = adminRows.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	_ = adminRows.Close()

	message := "Review submitted successfully. Thank you for submitting your review."
	if !ratingRecorded {
		message = "Review submitted successfully. Thank you for submitting another review. Your original rating for this email has been kept."
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"success": true, "message": message,
		"id": normalizeDBValue(id), "rating_recorded": ratingRecorded,
	})
	if s.email != nil {
		review := map[string]any{
			"id": normalizeDBValue(id), "reviewer_name": reviewerName,
			"reviewer_email": reviewerEmail, "feedback_changes": request.FeedbackChanges,
			"would_recommend": *request.WouldRecommend, "general_thoughts": request.GeneralThoughts,
			"rating": displayRating, "rating_recorded": ratingRecorded,
		}
		go s.sendReviewNotifications(reviewerEmail, adminEmails, review)
	}
}

func (s *Service) sendReviewNotifications(reviewerEmail string, adminEmails []string, review map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	name := html.EscapeString(fmt.Sprint(review["reviewer_name"]))
	body := html.EscapeString(fmt.Sprint(review["general_thoughts"]))
	recipients := make([]string, 0, len(adminEmails))
	seen := make(map[string]struct{}, len(adminEmails))
	for _, email := range strings.Split(s.adminEmail, ",") {
		if email = strings.TrimSpace(email); email != "" {
			adminEmails = append(adminEmails, email)
		}
	}
	for _, email := range adminEmails {
		email = strings.TrimSpace(email)
		if email == "" {
			continue
		}
		if _, exists := seen[email]; exists {
			continue
		}
		seen[email] = struct{}{}
		recipients = append(recipients, email)
	}
	reviewerEmailForHTML := html.EscapeString(reviewerEmail)
	feedback := html.EscapeString(fmt.Sprint(review["feedback_changes"]))
	rating := html.EscapeString(fmt.Sprint(review["rating"]))
	recommendation := "No"
	if wouldRecommend, ok := review["would_recommend"].(bool); ok && wouldRecommend {
		recommendation = "Yes"
	}
	for _, email := range recipients {
		_ = s.email.Send(ctx, auth.Email{
			From: supportEmailFrom, To: email, Subject: "New Store Review Submitted",
			HTML: fmt.Sprintf("<h2>New Store Review Submitted</h2><p>%s submitted a review for moderation.</p><p>Email: %s</p><p>Rating: %s/5</p><p>Would recommend: %s</p><p>Feedback: %s</p><p>%s</p>",
				name, reviewerEmailForHTML, rating, recommendation, feedback, body),
		})
	}
	_ = s.email.Send(ctx, auth.Email{
		From: supportEmailFrom, To: reviewerEmail, Subject: "Thank you for submitting your review",
		HTML: fmt.Sprintf("<h2>Thank You for Your Review</h2><p>Hello %s,</p><p>Your review has been submitted successfully. Thank you for helping us improve Nyle Store.</p><p>Our team will review it before it appears publicly.</p>",
			name),
	})
}

func (s *Service) reviewerRatingStatus(w http.ResponseWriter, r *http.Request) {
	email := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("email")))
	if email == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Email is required."})
		return
	}
	var rating sql.NullInt64
	err := s.db.QueryRowContext(r.Context(), `SELECT rating
		FROM store_reviews WHERE LOWER(reviewer_email) = $1 AND rating IS NOT NULL
		ORDER BY created_at ASC LIMIT 1`, email,
	).Scan(&rating)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	response := map[string]any{"has_rating": rating.Valid, "rating": nil}
	if rating.Valid {
		response["rating"] = rating.Int64
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Service) reviewStats(w http.ResponseWriter, r *http.Request) {
	var average sql.NullFloat64
	var total int64
	err := s.db.QueryRowContext(r.Context(), `WITH first_email_ratings AS (
		SELECT DISTINCT ON (LOWER(reviewer_email))
			LOWER(reviewer_email) AS reviewer_email, rating
		FROM store_reviews
		WHERE status = 'approved' AND rating IS NOT NULL
		ORDER BY LOWER(reviewer_email), created_at ASC
	)
	SELECT ROUND(AVG(rating), 1) AS average_rating, COUNT(*) AS total_reviews
	FROM first_email_ratings`).Scan(&average, &total)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	averageValue := any(0)
	if average.Valid {
		averageValue = average.Float64
	}
	writeJSON(w, http.StatusOK, map[string]any{"average_rating": averageValue, "total_reviews": total})
}

func (s *Service) listReviews(w http.ResponseWriter, r *http.Request) {
	query := `SELECT
		sr.*,
		COALESCE(rating_lookup.first_rating, sr.rating) AS display_rating,
		rating_lookup.first_rating_review_id,
		rating_lookup.total_reviews_by_email
	FROM store_reviews sr
	LEFT JOIN LATERAL (
		SELECT
			(SELECT first_rating.rating FROM store_reviews first_rating
				WHERE LOWER(first_rating.reviewer_email) = LOWER(sr.reviewer_email)
					AND first_rating.rating IS NOT NULL
				ORDER BY first_rating.created_at ASC LIMIT 1) AS first_rating,
			(SELECT first_rating.id FROM store_reviews first_rating
				WHERE LOWER(first_rating.reviewer_email) = LOWER(sr.reviewer_email)
					AND first_rating.rating IS NOT NULL
				ORDER BY first_rating.created_at ASC LIMIT 1) AS first_rating_review_id,
			(SELECT COUNT(*)::int FROM store_reviews same_email
				WHERE LOWER(same_email.reviewer_email) = LOWER(sr.reviewer_email)) AS total_reviews_by_email
	) rating_lookup ON true`
	args := make([]any, 0, 1)
	if status := r.URL.Query().Get("status"); status != "" {
		query += " WHERE sr.status = $1"
		args = append(args, status)
	}
	query += " ORDER BY sr.created_at DESC"
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	defer rows.Close()
	reviews, err := scanRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	writeJSON(w, http.StatusOK, reviews)
}

func (s *Service) updateReviewStatus(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Status != "pending" && request.Status != "approved" && request.Status != "rejected" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid status."})
		return
	}
	result, err := s.db.ExecContext(r.Context(),
		`UPDATE store_reviews SET status = $1, updated_at = NOW() WHERE id = $2 RETURNING id`,
		request.Status, r.PathValue("id"),
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	updated, err := result.RowsAffected()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Internal server error"})
		return
	}
	if updated == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Review not found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Review status updated successfully."})
}

func nullableInput(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func supportTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0
	case int:
		return typed != 0
	default:
		return true
	}
}

func parseJSInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed > float64(^uint(0)>>1) || typed < -float64(^uint(0)>>1)-1 {
			return 0, false
		}
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return int(parsed), err == nil
	case int:
		return typed, true
	case string:
		typed = strings.TrimLeft(typed, " \t\n\r")
		if typed == "" {
			return 0, false
		}
		end := 0
		if typed[0] == '+' || typed[0] == '-' {
			end++
		}
		startDigits := end
		for end < len(typed) && typed[end] >= '0' && typed[end] <= '9' {
			end++
		}
		if end == startDigits {
			return 0, false
		}
		parsed, err := strconv.Atoi(typed[:end])
		return parsed, err == nil
	default:
		return 0, false
	}
}

func sqlStateCode(err error) string {
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		return state.SQLState()
	}
	return ""
}
