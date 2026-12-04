package content_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPlatformMountsPublicAndAdminSupportContentRoutes(t *testing.T) {
	env := newContentTestEnvironment(t)

	routes := []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{http.MethodGet, "/api/faqs", "", http.StatusOK},
		{http.MethodPost, "/api/faqs", `{}`, http.StatusUnauthorized},
		{http.MethodDelete, "/api/faqs/17", "", http.StatusUnauthorized},
		{http.MethodPost, "/api/support/contact", `{}`, http.StatusBadRequest},
		{http.MethodGet, "/api/support/messages", "", http.StatusUnauthorized},
		{http.MethodPatch, "/api/support/messages/17/status", `{}`, http.StatusUnauthorized},
		{http.MethodPost, "/api/reports", `{}`, http.StatusBadRequest},
		{http.MethodGet, "/api/reports", "", http.StatusUnauthorized},
		{http.MethodPut, "/api/reports/17/resolve", `{}`, http.StatusUnauthorized},
		{http.MethodPost, "/api/reviews", `{}`, http.StatusBadRequest},
		{http.MethodGet, "/api/reviews/stats", "", http.StatusOK},
		{http.MethodGet, "/api/reviews/rating-status", "", http.StatusBadRequest},
		{http.MethodGet, "/api/reviews/admin/list", "", http.StatusUnauthorized},
		{http.MethodPatch, "/api/reviews/admin/17/status", `{}`, http.StatusUnauthorized},
		{http.MethodPost, "/api/newsletter/subscribe", `{}`, http.StatusBadRequest},
		{http.MethodGet, "/api/newsletter/subscribers", "", http.StatusUnauthorized},
		{http.MethodPost, "/api/newsletter/send", `{}`, http.StatusUnauthorized},
		{http.MethodGet, "/api/hero/active", "", http.StatusOK},
		{http.MethodPost, "/api/location", `{}`, http.StatusUnauthorized},
		{http.MethodGet, "/api/location", "", http.StatusUnauthorized},
		{http.MethodDelete, "/api/location/17", "", http.StatusUnauthorized},
	}

	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			status, _, body := env.request(t, route.method, route.path, route.body, false)
			if status != route.want {
				t.Fatalf("%s %s returned %d, want %d; response=%s",
					route.method, route.path, status, route.want, string(body))
			}
		})
	}
}

func TestPublicReportAndAdminResolutionPersistThroughMountedRoutes(t *testing.T) {
	env := newContentTestEnvironment(t)

	const submitBody = `{
		"reporter_name":"Buyer",
		"reporter_email":"buyer@example.test",
		"reporter_phone":"555-0100",
		"issue_category_id":2,
		"description":"Payment did not complete",
		"url":"/checkout"
	}`
	status, _, body := env.request(t, http.MethodPost, "/api/reports", submitBody, false)
	if status != http.StatusCreated {
		t.Fatalf("POST /api/reports returned %d: %s", status, string(body))
	}
	var submission struct {
		ID      int64 `json:"id"`
		Success bool  `json:"success"`
	}
	decodeContentResponse(t, body, &submission)
	if !submission.Success || submission.ID < 1 {
		t.Fatalf("unexpected report submission response: %s", string(body))
	}

	var email, issueTitle, issueStatus string
	if err := env.db.QueryRow(
		`SELECT reporter_email, issue_title, status FROM reported_issues WHERE id = $1`,
		submission.ID,
	).Scan(&email, &issueTitle, &issueStatus); err != nil {
		t.Fatal("read back persisted support report")
	}
	if email != "buyer@example.test" || issueTitle != "Payment Issue" || issueStatus != "open" {
		t.Fatalf("persisted report mismatch: email=%q title=%q status=%q", email, issueTitle, issueStatus)
	}

	status, _, body = env.request(t, http.MethodGet, "/api/reports?status=open&category=2", "", false)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthorized admin report list returned %d, want 401: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodGet, "/api/support/messages?status=open&category=2", "", true)
	if status != http.StatusOK || !strings.Contains(string(body), "buyer@example.test") {
		t.Fatalf("admin support list returned %d: %s", status, string(body))
	}

	resolvePath := fmt.Sprintf("/api/reports/%d/resolve", submission.ID)
	status, _, body = env.request(t, http.MethodPut, resolvePath, `{"resolution_message":"Refund issued"}`, true)
	if status != http.StatusOK || !strings.Contains(string(body), "resolved") {
		t.Fatalf("admin report resolution returned %d: %s", status, string(body))
	}
	var resolution string
	if err := env.db.QueryRow(
		`SELECT status, resolution_message FROM reported_issues WHERE id = $1`,
		submission.ID,
	).Scan(&issueStatus, &resolution); err != nil {
		t.Fatal("read back resolved support report")
	}
	if issueStatus != "resolved" || resolution != "Refund issued" {
		t.Fatalf("resolution was not persisted: status=%q message=%q", issueStatus, resolution)
	}
	if env.email.count() != 2 {
		t.Fatalf("support receipt and resolution email count = %d, want 2", env.email.count())
	}
}

func TestReportRouteRetainsValidationAndDuplicateProtection(t *testing.T) {
	env := newContentTestEnvironment(t)

	status, _, body := env.request(t, http.MethodPost, "/api/reports", `{"description":"Help"}`, false)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid report returned %d, want 400: %s", status, string(body))
	}

	const bodyForReport = `{"reporter_email":"buyer@example.test","issue_category_id":2,"description":"Need help"}`
	status, _, body = env.request(t, http.MethodPost, "/api/reports", bodyForReport, false)
	if status != http.StatusCreated {
		t.Fatalf("first report returned %d, want 201: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodPost, "/api/reports", bodyForReport, false)
	if status != http.StatusConflict {
		t.Fatalf("duplicate open report returned %d, want 409: %s", status, string(body))
	}
	var count int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM reported_issues`).Scan(&count); err != nil {
		t.Fatal("count persisted reports")
	}
	if count != 1 {
		t.Fatalf("duplicate report created %d rows, want 1", count)
	}
}
