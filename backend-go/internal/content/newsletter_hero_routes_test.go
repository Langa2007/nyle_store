package content_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestNewsletterSubscriptionAnnouncementAndPublicHeroFlows(t *testing.T) {
	env := newContentTestEnvironment(t)

	status, _, body := env.request(t, http.MethodPost, "/api/newsletter/subscribe",
		`{"email":"reader@example.test"}`, false)
	if status != http.StatusOK || !strings.Contains(string(body), `"success":true`) ||
		!strings.Contains(string(body), `"alreadySubscribed":false`) {
		t.Fatalf("newsletter subscription returned %d: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodPost, "/api/newsletter/subscribe",
		`{"email":"reader@example.test"}`, false)
	if status != http.StatusOK || !strings.Contains(string(body), `"alreadySubscribed":true`) {
		t.Fatalf("duplicate newsletter subscription returned %d: %s", status, string(body))
	}
	var subscriberCount int
	if err := env.db.QueryRow(
		`SELECT COUNT(*) FROM newsletter_subscribers WHERE email = $1`,
		"reader@example.test",
	).Scan(&subscriberCount); err != nil {
		t.Fatal("read back persisted newsletter subscription")
	}
	if subscriberCount != 1 {
		t.Fatalf("persisted subscriber count = %d, want 1", subscriberCount)
	}

	status, _, body = env.request(t, http.MethodGet, "/api/newsletter/subscribers", "", false)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthorized subscriber listing returned %d, want 401: %s", status, string(body))
	}
	status, _, body = env.request(t, http.MethodGet, "/api/newsletter/subscribers", "", true)
	if status != http.StatusOK || !strings.Contains(string(body), "reader@example.test") {
		t.Fatalf("admin subscriber listing returned %d: %s", status, string(body))
	}

	status, _, body = env.request(t, http.MethodPost, "/api/newsletter/send",
		`{"title":"Store news","message":"New products are available."}`, true)
	if status != http.StatusOK || !strings.Contains(string(body), `"sent":1`) {
		t.Fatalf("admin announcement send returned %d: %s", status, string(body))
	}
	var announcementCount, activityCount int
	if err := env.db.QueryRow(
		`SELECT COUNT(*) FROM announcements WHERE title = $1 AND message = $2`,
		"Store news", "New products are available.",
	).Scan(&announcementCount); err != nil {
		t.Fatal("read back persisted announcement")
	}
	if err := env.db.QueryRow(
		`SELECT COUNT(*) FROM activity_logs WHERE action = $1 AND target = $2`,
		"Sent Newsletter", "newsletter",
	).Scan(&activityCount); err != nil {
		t.Fatal("read back persisted newsletter activity")
	}
	if announcementCount != 1 || activityCount != 1 {
		t.Fatalf("announcement/activity persistence counts = %d/%d, want 1/1", announcementCount, activityCount)
	}
	if env.email.count() != 1 {
		t.Fatalf("newsletter email count = %d, want 1", env.email.count())
	}

	status, _, body = env.request(t, http.MethodGet, "/api/hero/active", "", false)
	if status != http.StatusOK || !strings.Contains(string(body), "Discover Amazing Products Daily") {
		t.Fatalf("public active hero response returned %d: %s", status, string(body))
	}
	var slideCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM hero_slides WHERE is_active = true`).Scan(&slideCount); err != nil {
		t.Fatal("read back seeded active hero slides")
	}
	if slideCount != 5 {
		t.Fatalf("active default hero slides = %d, want 5", slideCount)
	}
}
