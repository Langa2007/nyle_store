package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResendSenderUsesConfiguredProviderCredentialsAndEmailFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-provider-key" {
			t.Errorf("Authorization header = %q", got)
		}
		if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("Content-Type = %q", got)
		}
		var payload struct {
			From    string   `json:"from"`
			To      []string `json:"to"`
			Subject string   `json:"subject"`
			HTML    string   `json:"html"`
			Text    string   `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode provider request: %v", err)
		}
		if payload.From != "Nyle Test <test@example.test>" ||
			len(payload.To) != 1 || payload.To[0] != "buyer@example.test" ||
			payload.Subject != "Reset" || payload.HTML != "<p>Code</p>" || payload.Text != "Code" {
			t.Errorf("provider payload = %#v", payload)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	sender := ResendSender{APIKey: "test-provider-key", Endpoint: server.URL + "/emails"}
	if err := sender.Send(context.Background(), Email{
		From: "Nyle Test <test@example.test>", To: "buyer@example.test",
		Subject: "Reset", HTML: "<p>Code</p>", Text: "Code",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
}

func TestResendSenderRejectsMissingKeyAndProviderFailure(t *testing.T) {
	if err := (ResendSender{}).Send(context.Background(), Email{}); err == nil {
		t.Fatal("Send() without an API key unexpectedly succeeded")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":"unavailable"}`)
	}))
	defer server.Close()
	sender := ResendSender{APIKey: "test-key", Endpoint: server.URL}
	if err := sender.Send(context.Background(), Email{To: "buyer@example.test"}); err == nil {
		t.Fatal("Send() with provider failure unexpectedly succeeded")
	}
}
