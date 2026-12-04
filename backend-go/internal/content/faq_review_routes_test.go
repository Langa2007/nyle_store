package content_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAdminFAQAndReviewModerationFlowsPersist(t *testing.T) {
	env := newContentTestEnvironment(t)

	status, _, body := env.request(t, http.MethodPost, "/api/faqs",
		`{"question":"Where is my order?","answer":"Check your orders page.","category":"Orders","order_index":2}`,
		false)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthorized FAQ create returned %d, want 401: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodPost, "/api/faqs",
		`{"question":"Where is my order?","answer":"Check your orders page.","category":"Orders","order_index":2}`,
		true)
	if status != http.StatusCreated {
		t.Fatalf("admin FAQ create returned %d: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodGet, "/api/faqs", "", false)
	if status != http.StatusOK || !strings.Contains(string(body), "Where is my order?") {
		t.Fatalf("public FAQ read-back returned %d: %s", status, string(body))
	}
	var faqCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM faqs WHERE question = $1`, "Where is my order?").Scan(&faqCount); err != nil {
		t.Fatal("read back persisted FAQ")
	}
	if faqCount != 1 {
		t.Fatalf("persisted FAQ count = %d, want 1", faqCount)
	}

	const reviewBody = `{
		"reviewer_name":"Shopper",
		"reviewer_email":"shopper@example.test",
		"feedback_changes":"Checkout",
		"would_recommend":true,
		"general_thoughts":"Checkout was clear",
		"rating":5
	}`
	status, _, body = env.request(t, http.MethodPost, "/api/reviews", reviewBody, false)
	if status != http.StatusCreated {
		t.Fatalf("public review submission returned %d: %s", status, string(body))
	}
	var reviewID int64
	if err := env.db.QueryRow(
		`SELECT id FROM store_reviews WHERE reviewer_email = $1 ORDER BY created_at DESC LIMIT 1`,
		"shopper@example.test",
	).Scan(&reviewID); err != nil {
		t.Fatal("read back persisted review")
	}

	status, _, body = env.request(t, http.MethodGet, "/api/reviews/admin/list", "", false)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthorized moderation list returned %d, want 401: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodGet, "/api/reviews/admin/list?status=pending", "", true)
	if status != http.StatusOK || !strings.Contains(string(body), "shopper@example.test") {
		t.Fatalf("admin moderation list returned %d: %s", status, string(body))
	}

	statusPath := fmt.Sprintf("/api/reviews/admin/%d/status", reviewID)
	status, _, body = env.request(t, http.MethodPatch, statusPath, `{"status":"approved"}`, true)
	if status != http.StatusOK {
		t.Fatalf("admin review approval returned %d: %s", status, string(body))
	}
	var persistedStatus string
	if err := env.db.QueryRow(`SELECT status FROM store_reviews WHERE id = $1`, reviewID).Scan(&persistedStatus); err != nil {
		t.Fatal("read back moderated review")
	}
	if persistedStatus != "approved" {
		t.Fatalf("review status = %q, want approved", persistedStatus)
	}

	status, _, body = env.request(t, http.MethodGet, "/api/reviews/stats", "", false)
	if status != http.StatusOK || !strings.Contains(string(body), `"total_reviews":1`) ||
		!strings.Contains(string(body), `"average_rating":5`) {
		t.Fatalf("public review statistics returned %d: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodGet, "/api/reviews/rating-status?email=shopper%40example.test", "", false)
	if status != http.StatusOK || !strings.Contains(string(body), `"has_rating":true`) ||
		!strings.Contains(string(body), `"rating":5`) {
		t.Fatalf("public rating status returned %d: %s", status, string(body))
	}
}
