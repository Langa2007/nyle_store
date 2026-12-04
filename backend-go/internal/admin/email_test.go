package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type capturedProductStatusSender struct {
	emails chan auth.Email
}

func (s capturedProductStatusSender) Send(ctx context.Context, email auth.Email) error {
	select {
	case s.emails <- email:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestAdminProductApprovalDeliversConfiguredStatusEmail(t *testing.T) {
	emails := make(chan auth.Email, 1)
	handler, db, mock := newProductTestHandler(t, ProductIntegrations{
		Email:       capturedProductStatusSender{emails: emails},
		FrontendURL: "https://seller.example.test/",
		EmailFrom:   "Nyle Test <notify@example.test>",
	})
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT p\.vendor_id::text, v\.email.*FOR UPDATE OF p`).
		WithArgs("4").
		WillReturnRows(sqlmock.NewRows([]string{"vendor_id", "email"}).
			AddRow("7", "vendor@example.test"))
	mock.ExpectQuery(`SELECT current_approved_count, max_products FROM vendors WHERE id = \$1 FOR UPDATE`).
		WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"current", "maximum"}).AddRow(2, 5))
	mock.ExpectQuery(`UPDATE products SET status = 'approved'.*RETURNING \*`).
		WithArgs(float64(22), "4").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "name"}).
			AddRow(4, "approved", `Widget <script>alert(1)</script>`))
	mock.ExpectExec(`UPDATE vendors SET current_approved_count = current_approved_count \+ 1`).
		WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	request := httptest.NewRequest(http.MethodPut, "/api/admin/products/4/approve", nil)
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("approve response = %d %s", response.Code, response.Body.String())
	}

	select {
	case email := <-emails:
		if email.From != "Nyle Test <notify@example.test>" ||
			email.To != "vendor@example.test" ||
			email.Subject != `Your Product "Widget <script>alert(1)</script>" Has Been Approved` {
			t.Errorf("approval email headers = %#v", email)
		}
		if !strings.Contains(email.HTML, "https://seller.example.test/vendor/dashboard") ||
			strings.Contains(email.HTML, "<script>") ||
			!strings.Contains(email.HTML, "&lt;script&gt;") {
			t.Errorf("approval email HTML was not safely rendered: %s", email.HTML)
		}
	case <-time.After(time.Second):
		t.Fatal("configured product status email was not sent")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestRejectedProductStatusEmailEscapesReasonAndUsesConfiguredDashboard(t *testing.T) {
	subject, body := productStatusEmail(
		"https://seller.example.test/",
		map[string]any{"name": "Chair"},
		"rejected",
		"<script>unsafe</script>",
	)
	if subject != `Action Required: Product "Chair" Needs Changes` {
		t.Fatalf("rejection subject = %q", subject)
	}
	if !strings.Contains(body, "https://seller.example.test/vendor/dashboard") ||
		strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("rejection email body was not safely rendered: %s", body)
	}
}
