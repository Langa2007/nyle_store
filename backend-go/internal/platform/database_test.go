package platform

import (
	"net/url"
	"strings"
	"testing"
)

func TestPostgresURLRequiresTLSUnlessExplicitlyConfigured(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "URL default",
			input: "postgres://db.example/nyle",
			want:  "require",
		},
		{
			name:  "explicit SSL mode",
			input: "postgres://db.example/nyle?sslmode=verify-full",
			want:  "verify-full",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := url.Parse(postgresURL(tt.input))
			if err != nil {
				t.Fatalf("postgresURL() returned invalid URL: %v", err)
			}
			if mode := got.Query().Get("sslmode"); mode != tt.want {
				t.Errorf("sslmode = %q, want %q", mode, tt.want)
			}
		})
	}

	if got := postgresURL("host=localhost dbname=nyle"); !strings.Contains(got, "sslmode=require") {
		t.Errorf("keyword connection string = %q, want sslmode=require", got)
	}
}
