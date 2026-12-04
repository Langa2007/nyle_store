package admin

import (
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
	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestManagementRoutesAreMountedAndAdminProtected(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/vendors"},
		{http.MethodGet, "/api/admin/vendors/"},
		{http.MethodGet, "/api/admin/vendors/pending"},
		{http.MethodPatch, "/api/admin/vendors/12/approve"},
		{http.MethodPatch, "/api/admin/vendors/12/reject"},
		{http.MethodPut, "/api/admin/vendors/12/approve"},
		{http.MethodPut, "/api/admin/vendors/12/reject"},
		{http.MethodDelete, "/api/admin/vendors/12"},
		{http.MethodGet, "/api/admin/users/summary"},
		{http.MethodGet, "/api/admin/users/search?q=abcd"},
		{http.MethodGet, "/api/admin/users"},
		{http.MethodGet, "/api/admin/users/12"},
		{http.MethodDelete, "/api/admin/users/12"},
		{http.MethodPut, "/api/admin/users/12/promote"},
		{http.MethodPost, "/api/admin/categories"},
		{http.MethodPut, "/api/admin/categories/12"},
		{http.MethodDelete, "/api/admin/categories/12"},
		{http.MethodGet, "/api/admin/orders"},
		{http.MethodPut, "/api/admin/orders/12/status"},
		{http.MethodPost, "/api/admin/hero-slides"},
		{http.MethodGet, "/api/admin/hero-slides"},
		{http.MethodPut, "/api/admin/hero-slides/12"},
		{http.MethodDelete, "/api/admin/hero-slides/12"},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (mounted and protected); body=%s", response.Code, response.Body.String())
			}
		})
	}
	nonAdminRequest := httptest.NewRequest(http.MethodGet, "/api/admin/users", nil)
	nonAdminRequest.Header.Set("Authorization", "Bearer "+notificationToken(t, false))
	nonAdminResponse := httptest.NewRecorder()
	handler.ServeHTTP(nonAdminResponse, nonAdminRequest)
	if nonAdminResponse.Code != http.StatusForbidden {
		t.Fatalf("non-admin user-list status = %d, want 403", nonAdminResponse.Code)
	}

	mock.ExpectQuery(`SELECT c\.\*, COUNT\(p\.id\)::int AS product_count`).
		WillReturnError(errors.New("catalog database unavailable"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/categories", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("public category-list status = %d, want 500 rather than 404; body=%s", response.Code, response.Body.String())
	}
	body, contentType := multipartImageBody(t, "image", "category.png", "image-bytes")
	response = performAdminRequest(handler, http.MethodPost, "/api/admin/categories", body, contentType)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "Media upload support is not configured") {
		t.Fatalf("category media gap response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestCategoryImageUploadUsesMediaProviderURL(t *testing.T) {
	uploader := &capturedAdminMediaUploader{url: "https://res.cloudinary.test/category.png"}
	handler, db, mock := newOperationsTestHandler(t, uploader)
	defer db.Close()

	mock.ExpectQuery(`INSERT INTO categories \(name, image_url\)`).
		WithArgs("Shoes", uploader.url).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "image_url"}).AddRow(4, "Shoes", uploader.url))
	body, contentType := multipartImageBody(t, "image", "category.png", "image-bytes")
	response := performAdminRequest(handler, http.MethodPost, "/api/admin/categories", body, contentType)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), uploader.url) {
		t.Fatalf("category upload response = %d %s", response.Code, response.Body.String())
	}
	if uploader.calls != 1 || uploader.filename != "category.png" || uploader.content != "image-bytes" {
		t.Fatalf("media upload = %#v", uploader)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestVendorUserAndCategoryManagementContracts(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	vendorRows := sqlmock.NewRows([]string{"id", "legal_name", "company_name", "email", "status", "is_verified", "created_at"}).
		AddRow(4, "Acme Ltd", "Acme", "vendor@example.test", "pending", false, time.Unix(1, 0))
	mock.ExpectQuery(`SELECT id, legal_name, company_name, email, status, is_verified, created_at FROM vendors`).
		WillReturnRows(vendorRows)
	response := performAdminRequest(handler, http.MethodGet, "/api/admin/vendors/", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"company_name":"Acme"`) {
		t.Fatalf("vendor list response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`WHERE status = 'pending' ORDER BY created_at DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "legal_name", "company_name", "email", "status", "is_verified", "created_at"}))
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/vendors/pending", "", "")
	if response.Code != http.StatusOK || response.Body.String() != "[]\n" {
		t.Fatalf("pending vendor list response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(8))
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/users/summary", "", "")
	if response.Code != http.StatusOK || response.Body.String() != "{\"totalUsers\":8}\n" {
		t.Fatalf("user summary response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`LOWER\(email\) LIKE`).
		WithArgs("%joan%", "joan", "joan").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "created_at"}).
			AddRow(9, "Joan", "joan@example.test", time.Unix(2, 0)))
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/users/search?q=Joan", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"users":[`) {
		t.Fatalf("user search response = %d %s", response.Code, response.Body.String())
	}
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/users/search?q=abc", "", "")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "at least 4 characters") {
		t.Fatalf("short user search response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT id, name, email, is_admin, created_at FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "is_admin", "created_at"}).
			AddRow(10, "Sam", "sam@example.test", false, time.Unix(2, 0)))
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/users", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"is_admin":false`) {
		t.Fatalf("user list response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id, email, is_admin FROM users`).WithArgs("9").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_admin"}).AddRow(9, "joan@example.test", false))
	mock.ExpectExec(`DELETE FROM password_reset_tokens`).WithArgs("9").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`DELETE FROM users WHERE id = \$1 RETURNING id, email`).WithArgs("9").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email"}).AddRow(9, "joan@example.test"))
	mock.ExpectCommit()
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/users/9", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"message":"User deleted successfully"`) {
		t.Fatalf("user delete response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`UPDATE users SET role = 'admin'`).WithArgs("9").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "role"}).AddRow(9, "joan@example.test", "admin"))
	response = performAdminRequest(handler, http.MethodPut, "/api/admin/users/9/promote", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"role":"admin"`) {
		t.Fatalf("user promote response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`INSERT INTO categories \(name\)`).WithArgs("Shoes").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(3, "Shoes"))
	response = performAdminRequest(handler, http.MethodPost, "/api/admin/categories", `{"name":"Shoes"}`, "")
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"name":"Shoes"`) {
		t.Fatalf("category create response = %d %s", response.Code, response.Body.String())
	}
	response = performAdminRequest(handler, http.MethodPost, "/api/admin/categories", `{"name":""}`, "")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("empty category response = %d, want 400; body=%s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`UPDATE categories SET name = \$1 WHERE id = \$2 RETURNING \*`).
		WithArgs("Footwear", "3").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(3, "Footwear"))
	response = performAdminRequest(handler, http.MethodPut, "/api/admin/categories/3", `{"name":"Footwear"}`, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"name":"Footwear"`) {
		t.Fatalf("category update response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`DELETE FROM categories WHERE id = \$1 RETURNING id`).WithArgs("3").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(3))
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/categories/3", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Category deleted successfully") {
		t.Fatalf("category delete response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestAdminUserByIDReturnsSafeProfileAndNotFound(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	mock.ExpectQuery(`SELECT id, name, email, is_admin, created_at\s+FROM users\s+WHERE id = \$1`).
		WithArgs("12").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "is_admin", "created_at"}).
			AddRow(12, "Taylor", "taylor@example.test", false, time.Unix(5, 0)))
	response := performAdminRequest(handler, http.MethodGet, "/api/admin/users/12", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("user detail status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var user map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &user); err != nil {
		t.Fatalf("decode user detail: %v", err)
	}
	if user["id"] != float64(12) || user["email"] != "taylor@example.test" || user["password"] != nil {
		t.Fatalf("unexpected user detail: %#v", user)
	}

	mock.ExpectQuery(`SELECT id, name, email, is_admin, created_at\s+FROM users\s+WHERE id = \$1`).
		WithArgs("404").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "is_admin", "created_at"}))
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/users/404", "", "")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "User not found") {
		t.Fatalf("missing user response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestOrderAndHeroSlideManagementContracts(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	orderRows := sqlmock.NewRows([]string{
		"order_id", "status", "total_amount", "created_at", "user_id", "user_name", "user_email", "items",
	}).AddRow(2, "pending", 15.5, time.Unix(3, 0), 8, "Kai", "kai@example.test", []byte(`[{"product_id":7,"product_name":"Lamp","quantity":1,"price":15.5}]`))
	mock.ExpectQuery(`SELECT\s+o\.id AS order_id`).
		WillReturnRows(orderRows)
	response := performAdminRequest(handler, http.MethodGet, "/api/admin/orders", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("order list response = %d %s", response.Code, response.Body.String())
	}
	var listed []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode order list: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("order count = %d, want 1", len(listed))
	}
	if _, ok := listed[0]["items"].([]any); !ok {
		t.Fatalf("order items must be a JSON array, got %T: %#v", listed[0]["items"], listed[0]["items"])
	}

	mock.ExpectQuery(`UPDATE orders SET status = \$1 WHERE id = \$2 RETURNING \*`).
		WithArgs("shipped", "2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(2, "shipped"))
	response = performAdminRequest(handler, http.MethodPut, "/api/admin/orders/2/status", `{"status":"shipped"}`, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"order":{"id":2,"status":"shipped"}`) {
		t.Fatalf("order status response = %d %s", response.Code, response.Body.String())
	}

	heroRows := sqlmock.NewRows([]string{"id", "title", "image_url", "order_index"}).
		AddRow(5, "Hero", "https://example.test/hero.png", 0)
	mock.ExpectQuery(`SELECT \* FROM hero_slides ORDER BY order_index ASC`).
		WillReturnRows(heroRows)
	response = performAdminRequest(handler, http.MethodGet, "/api/admin/hero-slides", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"image_url":"https://example.test/hero.png"`) {
		t.Fatalf("hero list response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`INSERT INTO hero_slides`).
		WithArgs(nil, nil, "https://example.test/new.png", "Shop Now", "/products", int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "image_url"}).AddRow(6, "https://example.test/new.png"))
	response = performAdminRequest(handler, http.MethodPost, "/api/admin/hero-slides",
		`{"image_url":"https://example.test/new.png"}`, "")
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"id":6`) {
		t.Fatalf("hero create response = %d %s", response.Code, response.Body.String())
	}
	response = performAdminRequest(handler, http.MethodPost, "/api/admin/hero-slides", `{}`, "")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Image is required") {
		t.Fatalf("missing hero image response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`UPDATE hero_slides SET title = \$1, is_active = \$2, updated_at = now\(\)`).
		WithArgs("Spring", true, "6").
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "is_active"}).AddRow(6, "Spring", true))
	response = performAdminRequest(handler, http.MethodPut, "/api/admin/hero-slides/6",
		`{"title":"Spring","is_active":true}`, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"title":"Spring"`) {
		t.Fatalf("hero update response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`DELETE FROM hero_slides WHERE id = \$1 RETURNING id`).WithArgs("6").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(6))
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/hero-slides/6", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Slide deleted successfully") {
		t.Fatalf("hero delete response = %d %s", response.Code, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestVendorMutationsAndDeleteGuards(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	mock.ExpectExec(`UPDATE vendors SET status = \$1 WHERE id = \$2`).
		WithArgs("approved", "4").WillReturnResult(sqlmock.NewResult(0, 1))
	response := performAdminRequest(handler, http.MethodPatch, "/api/admin/vendors/4/approve", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor approved successfully") {
		t.Fatalf("vendor approve response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectExec(`UPDATE vendors SET status = \$1 WHERE id = \$2`).
		WithArgs("rejected", "4").WillReturnResult(sqlmock.NewResult(0, 1))
	response = performAdminRequest(handler, http.MethodPut, "/api/admin/vendors/4/reject", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor rejected successfully") {
		t.Fatalf("vendor reject response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectExec(`DELETE FROM vendors WHERE id = \$1`).
		WithArgs("4").WillReturnResult(sqlmock.NewResult(0, 1))
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/vendors/4", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor deleted successfully") {
		t.Fatalf("vendor delete response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id, email, is_admin FROM users`).WithArgs("8").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_admin"}).AddRow(8, "admin@example.test", true))
	mock.ExpectRollback()
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/users/8", "", "")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Admin accounts cannot be deleted") {
		t.Fatalf("admin deletion response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id, email, is_admin FROM users`).WithArgs("404").
		WillReturnRows(sqlmock.NewRows([]string{"id", "email", "is_admin"}))
	mock.ExpectRollback()
	response = performAdminRequest(handler, http.MethodDelete, "/api/admin/users/404", "", "")
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "User not found") {
		t.Fatalf("missing user deletion response = %d %s", response.Code, response.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestVendorApprovalAliasesAndPublicCategoryListReturnSuccess(t *testing.T) {
	handler, db, mock := newOperationsTestHandler(t)
	defer db.Close()

	mock.ExpectExec(`UPDATE vendors SET status = \$1 WHERE id = \$2`).
		WithArgs("approved", "4").WillReturnResult(sqlmock.NewResult(0, 1))
	response := performAdminRequest(handler, http.MethodPut, "/api/admin/vendors/4/approve", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor approved successfully") {
		t.Fatalf("PUT vendor approve response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectExec(`UPDATE vendors SET status = \$1 WHERE id = \$2`).
		WithArgs("rejected", "4").WillReturnResult(sqlmock.NewResult(0, 1))
	response = performAdminRequest(handler, http.MethodPatch, "/api/admin/vendors/4/reject", "", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Vendor rejected successfully") {
		t.Fatalf("PATCH vendor reject response = %d %s", response.Code, response.Body.String())
	}

	mock.ExpectQuery(`SELECT c\.\*, COUNT\(p\.id\)::int AS product_count`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "product_count"}).AddRow(3, "Shoes", 2))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/categories", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"product_count":2`) {
		t.Fatalf("public category-list response = %d %s", response.Code, response.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func newOperationsTestHandler(t *testing.T, media ...integrations.MediaUploader) (http.Handler, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	cfg := config.Config{
		JWTSecret:        testAccessSecret,
		JWTRefreshSecret: testRefreshSecret,
		JWTExpires:       "1h",
	}
	authService, err := auth.NewService(db, cfg, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	operations, err := NewOperationsService(db, authService.VerifyAdmin, OperationLimiters{}, media...)
	if err != nil {
		t.Fatalf("create admin operations service: %v", err)
	}
	notifications, err := NewNotificationService(db, authService.VerifyAdmin)
	if err != nil {
		t.Fatalf("create admin notification service: %v", err)
	}
	productOptions := make([]ProductIntegrations, 0, len(media))
	for _, uploader := range media {
		productOptions = append(productOptions, ProductIntegrations{Media: uploader})
	}
	products, err := NewProductService(db, authService.VerifyAdmin, ProductLimiters{}, productOptions...)
	if err != nil {
		t.Fatalf("create admin product service: %v", err)
	}
	return platform.NewHandler(cfg, authService, operations, notifications, products), db, mock
}

type capturedAdminMediaUploader struct {
	url      string
	filename string
	content  string
	calls    int
}

func (u *capturedAdminMediaUploader) Upload(_ context.Context, filename, _ string, source io.Reader) (string, error) {
	content, _ := io.ReadAll(source)
	u.calls++
	u.filename = filename
	u.content = string(content)
	return u.url, nil
}

func multipartImageBody(t *testing.T, field, filename, content string) (string, string) {
	t.Helper()
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatalf("write image form data: %v", err)
	}
	if field, err := writer.CreateFormField("name"); err != nil {
		t.Fatalf("CreateFormField() error = %v", err)
	} else if _, err := io.WriteString(field, "Shoes"); err != nil {
		t.Fatalf("write name form data: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return body.String(), writer.FormDataContentType()
}

func performAdminRequest(handler http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"is_admin": true,
		"exp":      time.Now().Add(time.Hour).Unix(),
	})
	signed, _ := token.SignedString([]byte(testAccessSecret))
	request.Header.Set("Authorization", "Bearer "+signed)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	} else if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
