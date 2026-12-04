package vendor

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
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
)

func testVendorHandler(t *testing.T, db *sql.DB, media ...integrations.MediaUploader) http.Handler {
	t.Helper()
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        "vendor-test-secret",
		JWTRefreshSecret: "vendor-test-refresh-secret",
		JWTExpires:       "1h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	service, err := NewService(db, authService.VendorAuth, Limiters{AdminAuth: authService.VerifyAdmin}, media...)
	if err != nil {
		t.Fatalf("create vendor service: %v", err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return mux
}

func vendorToken(t *testing.T) string {
	t.Helper()
	claims := jwt.MapClaims{
		"vendor_id": 7,
		"role":      "vendor",
		"exp":       time.Now().Add(time.Hour).Unix(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("vendor-test-secret"))
	if err != nil {
		t.Fatalf("sign vendor token: %v", err)
	}
	return token
}

type capturedVendorMediaUploader struct {
	calls []string
}

func (u *capturedVendorMediaUploader) Upload(_ context.Context, filename, _ string, source io.Reader) (string, error) {
	content, _ := io.ReadAll(source)
	u.calls = append(u.calls, filename+":"+string(content))
	return "https://res.cloudinary.test/" + filename, nil
}

func TestVendorMultipartProductInputUploadsMainAndGalleryImages(t *testing.T) {
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	for field, filename := range map[string]string{
		"main_image":     "main.jpg",
		"gallery_images": "gallery.webp",
	} {
		part, err := writer.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, "image-data")
	}
	if err := writer.WriteField("gallery_images", "https://existing.example/gallery.png"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products", strings.NewReader(body.String()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	uploader := &capturedVendorMediaUploader{}
	service := &Service{media: uploader}

	input, err := service.readInput(httptest.NewRecorder(), request)
	if err != nil {
		t.Fatalf("readInput() error = %v", err)
	}
	if got := input["image_url"]; got != "https://res.cloudinary.test/main.jpg" {
		t.Fatalf("image_url = %#v", got)
	}
	gallery, ok := input["gallery_images"].([]string)
	if !ok || len(gallery) != 2 || gallery[0] != "https://existing.example/gallery.png" ||
		gallery[1] != "https://res.cloudinary.test/gallery.webp" {
		t.Fatalf("gallery_images = %#v", input["gallery_images"])
	}
	if len(uploader.calls) != 2 {
		t.Fatalf("media uploader calls = %#v", uploader.calls)
	}
}

func TestVendorProductRoutesRequireVendorAuthentication(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	handler := testVendorHandler(t, db)
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/vendor/products"},
		{http.MethodPost, "/api/vendor/products/"},
		{http.MethodGet, "/api/vendor/products"},
		{http.MethodGet, "/api/vendor/products/"},
		{http.MethodPut, "/api/vendor/products/31"},
		{http.MethodDelete, "/api/vendor/products/31"},
		{http.MethodGet, "/api/vendor/products/stats"},
		{http.MethodPost, "/api/vendor/products/31/submit"},
		{http.MethodGet, "/api/vendor/products/drafts"},
		{http.MethodGet, "/api/vendor/products/pending"},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusUnauthorized, response.Body.String())
			}
		})
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database calls: %v", err)
	}
}

func TestCreateProductRejectsVendorAtProductLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT plan_type").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"plan_type", "max_products", "current_approved_count", "is_trusted_vendor", "status"}).
			AddRow("basic", 1, 1, false, "approved"))
	mock.ExpectRollback()

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products", bytes.NewBufferString(`{"name":"Sample","price":12.5}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["error"] != "Product limit reached" || body["current"] != float64(1) || body["max"] != float64(1) {
		t.Fatalf("unexpected product-limit response: %#v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestTrustedVendorCanCreateAndAutoApproveProduct(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT plan_type").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"plan_type", "max_products", "current_approved_count", "is_trusted_vendor", "status"}).
			AddRow("trusted", 10, 0, true, "approved"))
	mock.ExpectQuery("INSERT INTO products").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status"}).AddRow(55, "Sample", "approved"))
	mock.ExpectExec("UPDATE vendors SET current_approved_count = current_approved_count \\+ 1").
		WithArgs("7").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products",
		bytes.NewBufferString(`{"name":"Sample","price":12.5,"submit_for_approval":true}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusCreated, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "approved" || body["message"] != "Product created and approved" {
		t.Fatalf("unexpected auto-approval response: %#v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorMultipartProductUploadCompletesThroughMountedRoute(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT plan_type").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"plan_type", "max_products", "current_approved_count", "is_trusted_vendor", "status"}).
			AddRow("basic", 10, 0, false, "approved"))
	mock.ExpectQuery("INSERT INTO products").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status"}).AddRow(56, "Uploaded product", "draft"))
	mock.ExpectCommit()

	uploader := &capturedVendorMediaUploader{}
	handler := testVendorHandler(t, db, uploader)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("main_image", "main.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte("image-bytes"))
	if err := writer.WriteField("name", "Uploaded product"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("price", "12.5"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("vendor multipart product response = %d %s", response.Code, response.Body.String())
	}
	if len(uploader.calls) != 1 || uploader.calls[0] != "main.jpg:image-bytes" {
		t.Fatalf("media uploader calls = %#v", uploader.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL expectations: %v", err)
	}
}

func TestVendorDraftFilterReturnsOnlyVendorScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p\\.\\*").WithArgs("7", "draft", 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "variant_count", "total_stock"}).
			AddRow(31, "Draft item", 0, 4))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM products WHERE vendor_id").
		WithArgs("7", "draft").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodGet, "/api/vendor/products/drafts", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var body struct {
		Products   []map[string]any `json:"products"`
		Pagination struct {
			Page  int `json:"page"`
			Limit int `json:"limit"`
			Total int `json:"total"`
			Pages int `json:"pages"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Products) != 1 || body.Products[0]["name"] != "Draft item" {
		t.Fatalf("unexpected products: %#v", body.Products)
	}
	if body.Pagination.Page != 1 || body.Pagination.Limit != 20 || body.Pagination.Total != 1 || body.Pagination.Pages != 1 {
		t.Fatalf("unexpected pagination: %#v", body.Pagination)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorPendingFilterReturnsOnlyPendingProducts(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p\\.\\*").WithArgs("7", "pending", 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "variant_count", "total_stock"}).
			AddRow(42, "Review item", 0, 3))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM products WHERE vendor_id").
		WithArgs("7", "pending").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodGet, "/api/vendor/products/pending", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorProductListReturnsSuccess(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT p\\.\\*").WithArgs("7", 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "variant_count", "total_stock"}).
			AddRow(31, "Vendor item", 2, 8))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM products WHERE vendor_id").
		WithArgs("7").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodGet, "/api/vendor/products?page=1&limit=20", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestSubmitForApprovalOnlyAcceptsDraftOwnedByVendor(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT status FROM products").WithArgs("31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("draft"))
	mock.ExpectQuery("UPDATE products SET status = 'pending'").WithArgs("31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(31, "pending"))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products/31/submit", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["message"] != "Product submitted for admin approval" {
		t.Fatalf("unexpected submission response: %#v", body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorCanUpdateOwnedDraft(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status FROM products").WithArgs("31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("draft"))
	mock.ExpectQuery("UPDATE products SET description").WithArgs("Revised", "31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "description"}).AddRow(31, "Revised"))
	mock.ExpectCommit()

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPut, "/api/vendor/products/31", bytes.NewBufferString(`{"description":"Revised"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorCanDeleteOnlyOwnedProduct(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("DELETE FROM products WHERE id = \\$1 AND vendor_id = \\$2 RETURNING \\*").
		WithArgs("31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "vendor_id"}).AddRow(31, 7))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodDelete, "/api/vendor/products/31", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestVendorProductStatsIncludesQuota(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT status, COUNT\\(\\*\\) AS count").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"status", "count", "total_stock", "avg_price"}).
			AddRow("approved", 2, 8, 10.5))
	mock.ExpectQuery("SELECT plan_type, max_products, current_approved_count").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"plan_type", "max_products", "current_approved_count", "is_trusted_vendor"}).
			AddRow("basic", 5, 2, false))

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodGet, "/api/vendor/products/stats", nil)
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode stats response: %v", err)
	}
	limits := body["limits"].(map[string]any)
	if limits["used"] != float64(2) || limits["max"] != float64(5) || limits["remaining"] != float64(3) {
		t.Fatalf("unexpected limits: %#v", limits)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestCreateProductPersistsVariantsInTheProductTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT plan_type").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"plan_type", "max_products", "current_approved_count", "is_trusted_vendor", "status"}).
			AddRow("basic", 5, 0, false, "approved"))
	mock.ExpectQuery("INSERT INTO products").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "price", "stock"}).
			AddRow(55, "Sample", 12.5, 4))
	mock.ExpectExec("INSERT INTO product_variants").
		WithArgs(55, "S-1", 13.5, 2, sqlmock.AnyArg(), "https://cdn.example/variant-s.png").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPost, "/api/vendor/products", bytes.NewBufferString(
		`{"name":"Sample","price":12.5,"stock":4,"variant_data":"[{\"sku\":\"S-1\",\"price\":13.5,\"stock\":2,\"attributes\":{\"size\":\"S\"},\"image_url\":\"https://cdn.example/variant-s.png\"}]"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusCreated, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestUpdateProductReplacesVariantsWithinTheProductTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status FROM products").WithArgs("31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("draft"))
	mock.ExpectQuery("UPDATE products SET description").
		WithArgs("Revised", "31", "7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "description", "price", "stock"}).
			AddRow(31, "Revised", 15.0, 6))
	mock.ExpectExec("DELETE FROM product_variants WHERE product_id = \\$1").
		WithArgs("31").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("INSERT INTO product_variants").
		WithArgs(31, "S-2", 16.0, 3, sqlmock.AnyArg(), "https://cdn.example/variant-m.png").
		WillReturnResult(sqlmock.NewResult(3, 1))
	mock.ExpectCommit()

	handler := testVendorHandler(t, db)
	request := httptest.NewRequest(http.MethodPut, "/api/vendor/products/31", bytes.NewBufferString(
		`{"description":"Revised","variant_data":"[{\"sku\":\"S-2\",\"price\":16,\"stock\":3,\"attributes\":{\"size\":\"M\"},\"image_url\":\"https://cdn.example/variant-m.png\"}]"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+vendorToken(t))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
