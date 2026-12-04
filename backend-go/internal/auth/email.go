package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type ResendSender struct {
	APIKey   string
	Client   *http.Client
	Endpoint string
}

func (sender ResendSender) Send(ctx context.Context, email Email) error {
	if strings.TrimSpace(sender.APIKey) == "" {
		return fmt.Errorf("RESEND_API_KEY is required to send authentication email")
	}
	client := sender.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	payload := struct {
		From    string   `json:"from"`
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		HTML    string   `json:"html"`
		Text    string   `json:"text,omitempty"`
	}{
		From:    email.From,
		To:      []string{email.To},
		Subject: email.Subject,
		HTML:    email.HTML,
		Text:    email.Text,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode email request: %w", err)
	}
	endpoint := strings.TrimSpace(sender.Endpoint)
	if endpoint == "" {
		endpoint = "https://api.resend.com/emails"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create email request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+sender.APIKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("send authentication email: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("email provider returned HTTP %d", response.StatusCode)
	}
	return nil
}
