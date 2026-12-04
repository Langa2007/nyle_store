package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestProductRoutesCoverMountedAdminProductOperations(t *testing.T) {
	handler, db, _ := newProductTestHandler(t)
	defer db.Close()

	routes := []struct {
		method, path, pattern string
	}{
		{http.MethodPost, "/api/admin/products", "POST /api/admin/products"},
		{http.MethodGet, "/api/admin/products", "GET /api/admin/products"},
		{http.MethodPut, "/api/admin/products/12", "PUT /api/admin/products/{id}"},
		{http.MethodPut, "/api/admin/products/12/stock", "PUT /api/admin/products/{id}/stock"},
		{http.MethodPut, "/api/admin/products/12/toggle-hot-deal", "PUT /api/admin/products/{id}/toggle-hot-deal"},
		{http.MethodDelete, "/api/admin/products/12", "DELETE /api/admin/products/{id}"},
		{http.MethodGet, "/api/admin/products/pending", "GET /api/admin/products/pending"},
		{http.MethodPut, "/api/admin/products/12/approve", "PUT /api/admin/products/{id}/approve"},
		{http.MethodPut, "/api/admin/products/12/reject", "PUT /api/admin/products/{id}/reject"},
		{http.MethodPut, "/api/admin/products/12/approve-deal", "PUT /api/admin/products/{id}/approve-deal"},
		{http.MethodPut, "/api/admin/products/12/reject-deal", "PUT /api/admin/products/{id}/reject-deal"},
		{http.MethodGet, "/api/admin/vendors/products/pending", "GET /api/admin/vendors/products/pending"},
		{http.MethodPost, "/api/admin/vendors/products/12/approve", "POST /api/admin/vendors/products/{id}/approve"},
		{http.MethodPost, "/api/admin/vendors/products/12/reject", "POST /api/admin/vendors/products/{id}/reject"},
		{http.MethodPost, "/api/admin/vendors/products/bulk-approve", "POST /api/admin/vendors/products/bulk-approve"},
		{http.MethodPost, "/api/admin/vendors/create-or-select", "POST /api/admin/vendors/create-or-select"},
		{http.MethodGet, "/api/admin/vendors/active-list", "GET /api/admin/vendors/active-list"},
		{http.MethodGet, "/api/admin/vendors/details/7", "GET /api/admin/vendors/details/{id}"},
		{http.MethodGet, "/api/admin/vendors/7/products", "GET /api/admin/vendors/{vendor_id}/products"},
	}
	for _, route := range routes {
		request := httptest.NewRequest(route.method, route.path, nil)
		// NewHandler deliberately returns the middleware-wrapped handler. The
		// registered route is exercised below; route existence is proven by the
		// absence of the platform's "Cannot METHOD path" fallback.
		request.Header.Set("Authorization", "Bearer "+productToken(t, true))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if strings.Contains(response.Body.String(), "Cannot "+route.method) {
			t.Errorf("%s %s fell through route registration", route.method, route.path)
		}
	}
}

func TestAdminProductRoutesRequireAdministrator(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/admin/products"},
		{http.MethodGet, "/api/admin/products"},
		{http.MethodPut, "/api/admin/products/1"},
		{http.MethodPut, "/api/admin/products/1/stock"},
		{http.MethodPut, "/api/admin/products/1/toggle-hot-deal"},
		{http.MethodDelete, "/api/admin/products/1"},
		{http.MethodGet, "/api/admin/products/pending"},
		{http.MethodPut, "/api/admin/products/1/approve"},
		{http.MethodPut, "/api/admin/products/1/reject"},
		{http.MethodPut, "/api/admin/products/1/approve-deal"},
		{http.MethodPut, "/api/admin/products/1/reject-deal"},
		{http.MethodGet, "/api/admin/vendors/products/pending"},
		{http.MethodPost, "/api/admin/vendors/products/1/approve"},
		{http.MethodPost, "/api/admin/vendors/products/1/reject"},
		{http.MethodPost, "/api/admin/vendors/products/bulk-approve"},
		{http.MethodPost, "/api/admin/vendors/create-or-select"},
		{http.MethodGet, "/api/admin/vendors/active-list"},
		{http.MethodGet, "/api/admin/vendors/details/1"},
		{http.MethodGet, "/api/admin/vendors/1/products"},
	} {
		for _, token := range []string{"", productToken(t, false)} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			want := http.StatusUnauthorized
			if token != "" {
				want = http.StatusForbidden
			}
			if response.Code != want {
				t.Errorf("%s %s status = %d, want %d", route.method, route.path, response.Code, want)
			}
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminProductCreateValidatesRequiredFieldsBeforeDatabase(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/admin/products",
		strings.NewReader(`{"name":"Chair","price":0,"vendor_id":1}`))
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Name, price, and vendor are required") {
		t.Fatalf("invalid create response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminProductMethodsReturnSuccessThroughMountedHandler(t *testing.T) {
	tests := []struct {
		name, method, path, body string
		expect                   func(sqlmock.Sqlmock)
	}{
		{
			name: "create", method: http.MethodPost, path: "/api/admin/products",
			body: `{"name":"Chair","price":"9.50","vendor_id":"7"}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectBegin()
				mock.ExpectQuery(`SELECT legal_name FROM vendors WHERE id = \$1`).WithArgs("7").
					WillReturnRows(sqlmock.NewRows([]string{"legal_name"}).AddRow("Vendor"))
				mock.ExpectQuery(`(?s)INSERT INTO products \(name, description.*RETURNING \*`).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(40, "Chair"))
				mock.ExpectCommit()
				mock.ExpectQuery(`(?s)SELECT p\.\*, v\.legal_name AS vendor_name.*WHERE p\.id = \$1`).
					WithArgs(int64(40)).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name", "vendor_name"}).AddRow(40, "Chair", "Vendor"))
			},
		},
		{
			name: "list", method: http.MethodGet, path: "/api/admin/products",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)SELECT p\.\*, v\.legal_name AS vendor_name.*ORDER BY p\.created_at DESC`).
					WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(40, "Chair"))
			},
		},
		{
			name: "update", method: http.MethodPut, path: "/api/admin/products/40",
			body: `{"name":"Updated"}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`UPDATE products SET name = \$1, updated_at = NOW\(\) WHERE id = \$2 RETURNING \*`).
					WithArgs("Updated", "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(40, "Updated"))
			},
		},
		{
			name: "stock", method: http.MethodPut, path: "/api/admin/products/40/stock",
			body: `{"stock":"9"}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`UPDATE products SET stock = \$1, updated_at = NOW\(\)`).
					WithArgs(int64(9), "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "stock", "name"}).AddRow(40, 9, "Chair"))
			},
		},
		{
			name: "hot deal toggle", method: http.MethodPut, path: "/api/admin/products/40/toggle-hot-deal",
			body: `{"is_hot_deal":true}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)UPDATE products SET is_hot_deal = \$1.*RETURNING id, name, is_hot_deal, deal_status`).
					WithArgs(true, "approved", "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "name", "is_hot_deal", "deal_status"}).
						AddRow(40, "Chair", true, "approved"))
			},
		},
		{
			name: "delete", method: http.MethodDelete, path: "/api/admin/products/40",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectBegin()
				mock.ExpectQuery(`(?s)SELECT p\.name, v\.email, v\.legal_name.*WHERE p\.id = \$1`).
					WithArgs("40").WillReturnRows(sqlmock.NewRows([]string{"name", "email", "legal_name"}).
					AddRow("Chair", "vendor@example.test", "Vendor"))
				mock.ExpectExec(`DELETE FROM product_variants WHERE product_id = \$1`).WithArgs("40").
					WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectExec(`DELETE FROM vendor_shipping_zones WHERE product_id = \$1`).WithArgs("40").
					WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(`DELETE FROM products WHERE id = \$1 RETURNING \*`).WithArgs("40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(40, "Chair"))
				mock.ExpectCommit()
			},
		},
		{
			name: "pending", method: http.MethodGet, path: "/api/admin/products/pending",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)SELECT p\.\*, v\.id AS vendor_id.*ORDER BY p\.submitted_at ASC`).
					WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(41, "pending"))
			},
		},
		{
			name: "approve", method: http.MethodPut, path: "/api/admin/products/40/approve",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectBegin()
				mock.ExpectQuery(`(?s)SELECT p\.vendor_id::text, v\.email.*FOR UPDATE OF p`).
					WithArgs("40").WillReturnRows(sqlmock.NewRows([]string{"vendor_id", "email"}).
					AddRow("7", "vendor@example.test"))
				mock.ExpectQuery(`SELECT current_approved_count, max_products FROM vendors WHERE id = \$1 FOR UPDATE`).
					WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"current", "maximum"}).AddRow(2, 5))
				mock.ExpectQuery(`UPDATE products SET status = 'approved'.*RETURNING \*`).
					WithArgs(float64(22), "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(40, "approved"))
				mock.ExpectExec(`UPDATE vendors SET current_approved_count = current_approved_count \+ 1`).
					WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			},
		},
		{
			name: "reject", method: http.MethodPut, path: "/api/admin/products/40/reject",
			body: `{"reason":"Does not meet product policy"}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)UPDATE products SET status = 'rejected'.*RETURNING \*`).
					WithArgs(float64(22), "Does not meet product policy", "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "status", "vendor_email"}).
						AddRow(40, "rejected", "vendor@example.test"))
			},
		},
		{
			name: "approve deal", method: http.MethodPut, path: "/api/admin/products/40/approve-deal",
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)UPDATE products SET deal_status = 'approved'.*RETURNING \*`).
					WithArgs(float64(22), "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "deal_status", "is_hot_deal"}).
						AddRow(40, "approved", true))
			},
		},
		{
			name: "reject deal", method: http.MethodPut, path: "/api/admin/products/40/reject-deal",
			body: `{"reason":"Not this time"}`,
			expect: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery(`(?s)UPDATE products SET deal_status = 'rejected'.*RETURNING \*`).
					WithArgs(float64(22), "Not this time", "40").
					WillReturnRows(sqlmock.NewRows([]string{"id", "deal_status", "is_deal_requested"}).
						AddRow(40, "rejected", false))
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, db, mock := newProductTestHandler(t)
			defer db.Close()
			test.expect(mock)
			request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+productToken(t, true))
			if test.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code < http.StatusOK || response.Code >= http.StatusMultipleChoices {
				t.Fatalf("%s %s = %d %s", test.method, test.path, response.Code, response.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAdminProductMultipartUploadCompletesThroughMountedRoute(t *testing.T) {
	uploader := &capturedProductMediaUploader{url: "https://res.cloudinary.test/product.png"}
	handler, db, mock := newProductTestHandler(t, ProductIntegrations{Media: uploader})
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT legal_name FROM vendors WHERE id = \$1`).
		WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"legal_name"}).AddRow("Vendor"))
	mock.ExpectQuery(`(?s)INSERT INTO products \(name, description.*RETURNING \*`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(41, "Chair"))
	mock.ExpectCommit()
	mock.ExpectQuery(`(?s)SELECT p\.\*, v\.legal_name AS vendor_name.*WHERE p\.id = \$1`).
		WithArgs(int64(41)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "vendor_name"}).AddRow(41, "Chair", "Vendor"))

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("main_image", "chair.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte("image-bytes"))
	for key, value := range map[string]string{
		"name": "Chair", "price": "9.50", "vendor_id": "7",
	} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/products", &body)
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), "Chair") {
		t.Fatalf("admin product multipart response = %d %s", response.Code, response.Body.String())
	}
	if uploader.calls != 1 || uploader.filename != "chair.png" || uploader.content != "image-bytes" {
		t.Fatalf("media upload = %#v", uploader)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestAdminPendingProductsReturnsRowsAndDatabaseErrors(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()
	mock.ExpectQuery(`(?s)SELECT p\.\*, v\.id AS vendor_id.*ORDER BY p\.submitted_at ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "vendor_name"}).
			AddRow(9, "pending", "Vendor"))
	request := httptest.NewRequest(http.MethodGet, "/api/admin/products/pending", nil)
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var products []map[string]any
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &products) != nil ||
		len(products) != 1 || products[0]["status"] != "pending" {
		t.Fatalf("pending response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`(?s)SELECT p\.\*, v\.id AS vendor_id.*ORDER BY p\.submitted_at ASC`).
		WillReturnError(errors.New("db down"))
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/api/admin/products/pending", nil)
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError ||
		!strings.Contains(response.Body.String(), "Failed to fetch pending products") {
		t.Fatalf("database error = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminProductApprovalEnforcesLimitAndCommitsUpdates(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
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
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(4, "approved"))
	mock.ExpectExec(`UPDATE vendors SET current_approved_count = current_approved_count \+ 1`).
		WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	request := httptest.NewRequest(http.MethodPut, "/api/admin/products/4/approve", nil)
	request.Header.Set("Authorization", "Bearer "+productToken(t, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"message":"Product approved successfully"`) {
		t.Fatalf("approval response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminProductRejectionAndDealRejectionValidateReason(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()
	for _, route := range []struct{ path, body, expected string }{
		{"/api/admin/products/4/reject", `{"reason":"short"}`, "minimum 10 characters"},
		{"/api/admin/products/4/reject-deal", `{"reason":"no"}`, "minimum 5 characters"},
	} {
		request := httptest.NewRequest(http.MethodPut, route.path, strings.NewReader(route.body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+productToken(t, true))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), route.expected) {
			t.Errorf("%s response = %d %s", route.path, response.Code, response.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminVendorProductApprovalAliasesPreserveContracts(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()
	token := productToken(t, true)

	mock.ExpectQuery(`(?s)SELECT p\.\*, v\.id AS vendor_id.*ORDER BY p\.submitted_at ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(4, "pending"))
	request := httptest.NewRequest(http.MethodGet, "/api/admin/vendors/products/pending", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"pending"`) {
		t.Fatalf("pending products alias = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT p\.vendor_id::text, v\.email.*FOR UPDATE OF p`).
		WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"vendor_id", "email"}).AddRow("9", "vendor@example.test"))
	mock.ExpectQuery(`SELECT current_approved_count, max_products FROM vendors WHERE id = \$1 FOR UPDATE`).
		WithArgs("9").WillReturnRows(sqlmock.NewRows([]string{"current", "maximum"}).AddRow(1, 4))
	mock.ExpectQuery(`UPDATE products SET status = 'approved'.*RETURNING \*`).
		WithArgs(float64(22), "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(7, "approved"))
	mock.ExpectExec(`UPDATE vendors SET current_approved_count = current_approved_count \+ 1`).
		WithArgs("9").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/7/approve", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Product approved successfully"`) {
		t.Fatalf("approval alias = %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/7/reject",
		strings.NewReader(`{"reason":"short"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "minimum 10 characters") {
		t.Fatalf("invalid rejection alias = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`UPDATE products SET status = 'rejected'.*RETURNING \*, \(SELECT email FROM vendors WHERE id = products\.vendor_id\) AS vendor_email`).
		WithArgs(float64(22), "policy violation", "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(7, "rejected"))
	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/7/reject",
		strings.NewReader(`{"reason":"policy violation"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Product rejected"`) {
		t.Fatalf("rejection alias = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminVendorHelperRoutesPreserveContracts(t *testing.T) {
	handler, db, mock := newProductTestHandler(t)
	defer db.Close()
	token := productToken(t, true)

	mock.ExpectQuery(`(?s)SELECT id, legal_name, email, business_type,.*FROM vendors WHERE status = 'active' ORDER BY legal_name`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name", "email", "business_type", "created_at", "status"}).
			AddRow(7, "Active Vendor", "vendor@example.test", "retail", time.Now(), "active"))
	request := httptest.NewRequest(http.MethodGet, "/api/admin/vendors/active-list", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"legal_name":"Active Vendor"`) {
		t.Fatalf("active vendor list = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`(?s)SELECT v\.\*,.*WHERE v\.id = \$1.*GROUP BY v\.id`).
		WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name", "product_count", "avg_rating"}).
		AddRow(7, "Active Vendor", "3", "4.5"))
	request = httptest.NewRequest(http.MethodGet, "/api/admin/vendors/details/7", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"product_count":"3"`) ||
		!strings.Contains(response.Body.String(), `"avg_rating":"4.5"`) {
		t.Fatalf("vendor details = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`(?s)SELECT p\.\*, COUNT\(pv\.id\)::text AS variant_count.*WHERE p\.vendor_id = \$1.*GROUP BY p\.id ORDER BY p\.created_at DESC`).
		WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "variant_count"}).
		AddRow(12, "Chair", "2"))
	request = httptest.NewRequest(http.MethodGet, "/api/admin/vendors/7/products", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"variant_count":"2"`) {
		t.Fatalf("vendor products = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT id, legal_name FROM vendors WHERE id = \$1`).
		WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name"}).AddRow(7, "Active Vendor"))
	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/create-or-select",
		strings.NewReader(`{"vendor_id":"7"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"vendor_id":"7"`) ||
		!strings.Contains(response.Body.String(), `"vendor_name":"Active Vendor"`) {
		t.Fatalf("select vendor = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`(?s)INSERT INTO vendors.*RETURNING id, legal_name`).
		WithArgs("New Vendor", "new@example.test", nil, nil, nil, nil, nil, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name"}).AddRow(8, "New Vendor"))
	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/create-or-select",
		strings.NewReader(`{"legal_name":"New Vendor","email":"new@example.test"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"vendor_id":8`) {
		t.Fatalf("create vendor = %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/admin/vendors/random/unknown", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound ||
		response.Body.String() != "Cannot GET /api/admin/vendors/random/unknown" {
		t.Fatalf("unmatched vendor helper = %d %q", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/create-or-select",
		strings.NewReader(`{"legal_name":"New Vendor"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Legal name and email are required") {
		t.Fatalf("invalid create vendor = %d %s", response.Code, response.Body.String())
	}

	var uploadBody bytes.Buffer
	writer := multipart.NewWriter(&uploadBody)
	file, err := writer.CreateFormFile("company_logo", "logo.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("logo")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/admin/vendors/create-or-select", &uploadBody)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable ||
		!strings.Contains(response.Body.String(), "Company logo upload support is not configured") {
		t.Fatalf("unavailable company logo upload = %d %s", response.Code, response.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminVendorBulkApproveValidatesLimitsAndCommitsAtomically(t *testing.T) {
	token := productToken(t, true)
	t.Run("success", func(t *testing.T) {
		handler, db, mock := newProductTestHandler(t)
		defer db.Close()
		mock.ExpectBegin()
		mock.ExpectQuery(`(?s)SELECT p\.id::text, p\.vendor_id::text.*FOR UPDATE OF p`).
			WithArgs(int64(4), int64(5)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "vendor_id"}).
				AddRow("4", "7").AddRow("5", "7"))
		mock.ExpectQuery(`SELECT current_approved_count, max_products FROM vendors WHERE id = \$1 FOR UPDATE`).
			WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"current", "maximum"}).AddRow(2, 5))
		mock.ExpectQuery(`(?s)UPDATE products SET status = 'approved'.*WHERE id IN \(\$2, \$3\) RETURNING \*`).
			WithArgs(float64(22), int64(4), int64(5)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).
				AddRow(4, "approved").AddRow(5, "approved"))
		mock.ExpectExec(`UPDATE vendors SET current_approved_count = current_approved_count \+ \$1 WHERE id = \$2`).
			WithArgs(int64(2), "7").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		request := httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/bulk-approve",
			strings.NewReader(`{"product_ids":[4,5]}`))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK ||
			!strings.Contains(response.Body.String(), `"approved_count":2`) ||
			!strings.Contains(response.Body.String(), `"2 products approved successfully"`) {
			t.Fatalf("bulk approval = %d %s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("vendor limit", func(t *testing.T) {
		handler, db, mock := newProductTestHandler(t)
		defer db.Close()
		mock.ExpectBegin()
		mock.ExpectQuery(`(?s)SELECT p\.id::text, p\.vendor_id::text.*FOR UPDATE OF p`).
			WithArgs(int64(4)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "vendor_id"}).AddRow("4", "7"))
		mock.ExpectQuery(`SELECT current_approved_count, max_products FROM vendors WHERE id = \$1 FOR UPDATE`).
			WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"current", "maximum"}).AddRow(5, 5))
		mock.ExpectRollback()

		request := httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/bulk-approve",
			strings.NewReader(`{"product_ids":[4]}`))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden ||
			!strings.Contains(response.Body.String(), `"Vendor product limit exceeded"`) ||
			!strings.Contains(response.Body.String(), `"attempted":1`) {
			t.Fatalf("bulk limit response = %d %s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("empty IDs", func(t *testing.T) {
		handler, db, mock := newProductTestHandler(t)
		defer db.Close()
		request := httptest.NewRequest(http.MethodPost, "/api/admin/vendors/products/bulk-approve",
			strings.NewReader(`{"product_ids":[]}`))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Product IDs array is required") {
			t.Fatalf("empty IDs response = %d %s", response.Code, response.Body.String())
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNewProductServiceRequiresDependencies(t *testing.T) {
	if _, err := NewProductService(nil, func(next http.Handler) http.Handler { return next }, ProductLimiters{}); err == nil {
		t.Fatal("NewProductService(nil, authorize) unexpectedly succeeded")
	}
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := NewProductService(db, nil, ProductLimiters{}); err == nil {
		t.Fatal("NewProductService(db, nil) unexpectedly succeeded")
	}
}

func newProductTestHandler(t *testing.T, configured ...ProductIntegrations) (http.Handler, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		JWTSecret:        "admin-product-test-access",
		JWTRefreshSecret: "admin-product-test-refresh",
		JWTExpires:       "1h",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewProductService(db, authService.VerifyAdmin, ProductLimiters{}, configured...)
	if err != nil {
		t.Fatal(err)
	}

	return platform.NewHandler(cfg, service), db, mock
}

type capturedProductMediaUploader struct {
	url      string
	filename string
	content  string
	calls    int
}

func (u *capturedProductMediaUploader) Upload(_ context.Context, filename, _ string, source io.Reader) (string, error) {
	content, _ := io.ReadAll(source)
	u.calls++
	u.filename = filename
	u.content = string(content)
	return u.url, nil
}

func productToken(t *testing.T, isAdmin bool) string {
	t.Helper()
	claims := jwt.MapClaims{
		"id": 22, "is_admin": isAdmin,
		"exp": time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	value, err := token.SignedString([]byte("admin-product-test-access"))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
