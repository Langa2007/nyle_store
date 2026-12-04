package commerce_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

const orderJWTSecret = "commerce-order-test-secret"

func newOrderHarness(t *testing.T) (*sql.DB, sqlmock.Sqlmock, http.Handler) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        orderJWTSecret,
		JWTRefreshSecret: "commerce-order-refresh-test-secret",
		JWTExpires:       "1h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	orderService, err := commerce.NewOrderService(db, authService.UserAuth, authService.VerifyAdmin, nil)
	if err != nil {
		t.Fatalf("create order service: %v", err)
	}
	handler := platform.NewHandler(config.Config{}, orderService)
	return db, mock, handler
}

func orderToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	claims["exp"] = time.Now().Add(time.Hour).Unix()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(orderJWTSecret))
	if err != nil {
		t.Fatalf("sign test token: %v", err)
	}
	return token
}

func requestOrder(handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestAdminOrderCreationLocksStockAndCommitsOrderAtomically(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT price, stock FROM products WHERE id = $1 FOR UPDATE")).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"price", "stock"}).AddRow("12.50", 8))
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO orders (user_id, total_amount, shipping_location_id, shipping_address)\n\t\t\t VALUES ($1, $2, $3, $4) RETURNING id")).
		WithArgs(int64(7), float64(25), nil, "12 Test St").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(55))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT price, vendor_id FROM products WHERE id = $1")).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"price", "vendor_id"}).AddRow("12.50", 4))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO order_items (order_id, product_id, vendor_id, quantity, price)\n\t\t\t VALUES ($1, $2, $3, $4, $5)")).
		WithArgs(int64(55), int64(10), int64(4), int64(2), float64(12.5)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE products SET stock = stock - $1 WHERE id = $2")).
		WithArgs(int64(2), int64(10)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	response := requestOrder(handler, http.MethodPost, "/api/orders",
		`{"user_id":7,"items":[{"product_id":10,"quantity":2}],"shipping_address":"12 Test St"}`, "")
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", response.Code, response.Body)
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result["message"] != "Order placed successfully" || result["order_id"] != float64(55) || result["total"] != float64(25) {
		t.Errorf("unexpected order response: %#v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestCustomerOrderCreationUsesAuthenticatedUser(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT price, stock FROM products WHERE id = $1 FOR UPDATE")).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"price", "stock"}).AddRow("9.00", 3))
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO orders (user_id, total_amount, shipping_location_id, shipping_address)\n\t\t\t VALUES ($1, $2, $3, $4) RETURNING id")).
		WithArgs(int64(42), float64(9), nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(56))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT price, vendor_id FROM products WHERE id = $1")).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"price", "vendor_id"}).AddRow("9.00", nil))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO order_items (order_id, product_id, vendor_id, quantity, price)\n\t\t\t VALUES ($1, $2, $3, $4, $5)")).
		WithArgs(int64(56), int64(10), nil, int64(1), float64(9)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE products SET stock = stock - $1 WHERE id = $2")).
		WithArgs(int64(1), int64(10)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	token := orderToken(t, jwt.MapClaims{"id": float64(42)})
	response := requestOrder(handler, http.MethodPost, "/api/customer/orders",
		`{"product_id":10,"quantity":1}`, token)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", response.Code, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestCustomerOrderCreationRequiresAuthentication(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	response := requestOrder(handler, http.MethodPost, "/api/customer/orders", `{"product_id":10,"quantity":1}`, "")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", response.Code, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected database call: %v", err)
	}
}

func TestInsufficientStockRollsBackOrderTransaction(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT price, stock FROM products WHERE id = $1 FOR UPDATE")).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{"price", "stock"}).AddRow("12.50", 1))
	mock.ExpectRollback()

	response := requestOrder(handler, http.MethodPost, "/api/orders",
		`{"user_id":7,"items":[{"product_id":10,"quantity":2}]}`, "")
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", response.Code, response.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode failure response: %v", err)
	}
	if body["details"] != "Insufficient stock for Product ID 10" {
		t.Errorf("details = %q", body["details"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestCustomerOrderListAndDetailRoutes(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, total_amount AS total, status, created_at FROM orders WHERE user_id = $1 ORDER BY created_at DESC")).
		WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "total", "status", "created_at"}).
			AddRow(55, "25.00", "pending", time.Unix(1, 0).UTC()))
	list := requestOrder(handler, http.MethodGet, "/api/customer/orders?user_id=7", "", "")
	if list.Code != http.StatusOK || !bytes.Contains(list.Body.Bytes(), []byte(`"total":"25.00"`)) {
		t.Fatalf("customer list response: status=%d body=%s", list.Code, list.Body)
	}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders WHERE id = $1")).
		WithArgs("55").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "total_amount"}).AddRow(55, 7, "25.00"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT oi.*, p.name, p.image\n\t\t FROM order_items oi\n\t\t LEFT JOIN products p ON p.id = oi.product_id\n\t\t WHERE oi.order_id = $1")).
		WithArgs("55").
		WillReturnRows(sqlmock.NewRows([]string{"product_id", "quantity", "price", "name", "image"}).
			AddRow(10, 2, "12.50", "Product", "image.jpg"))
	token := orderToken(t, jwt.MapClaims{"id": float64(7), "role": "user"})
	detail := requestOrder(handler, http.MethodGet, "/api/customer/orders/55", "", token)
	if detail.Code != http.StatusOK || !bytes.Contains(detail.Body.Bytes(), []byte(`"order"`)) ||
		!bytes.Contains(detail.Body.Bytes(), []byte(`"items"`)) {
		t.Fatalf("customer detail response: status=%d body=%s", detail.Code, detail.Body)
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders WHERE id = $1")).
		WithArgs("55").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "total_amount"}).AddRow(55, 7, "25.00"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT oi.*, p.name, p.image\n\t\t FROM order_items oi\n\t\t LEFT JOIN products p ON p.id = oi.product_id\n\t\t WHERE oi.order_id = $1")).
		WithArgs("55").
		WillReturnRows(sqlmock.NewRows([]string{"product_id", "quantity", "price", "name", "image"}).
			AddRow(10, 2, "12.50", "Product", "image.jpg"))
	alias := requestOrder(handler, http.MethodGet, "/api/orders/55", "", token)
	if alias.Code != http.StatusOK || !bytes.Contains(alias.Body.Bytes(), []byte(`"order"`)) ||
		!bytes.Contains(alias.Body.Bytes(), []byte(`"items"`)) {
		t.Fatalf("compatibility detail response: status=%d body=%s", alias.Code, alias.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestCustomerOrderDetailsRequireAuthenticationAndHideOtherUsersOrders(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	for _, path := range []string{"/api/customer/orders/55", "/api/orders/55"} {
		response := requestOrder(handler, http.MethodGet, path, "", "")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s without auth status = %d, want 401", path, response.Code)
		}
	}

	token := orderToken(t, jwt.MapClaims{"id": float64(7), "role": "user"})
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders WHERE id = $1")).
		WithArgs("55").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "total_amount"}).AddRow(55, 8, "25.00"))
	response := requestOrder(handler, http.MethodGet, "/api/orders/55", "", token)
	if response.Code != http.StatusNotFound {
		t.Fatalf("other user's order status = %d, want 404; body=%s", response.Code, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestOrderRoutesAreMountedAndAdminOperationsRequireAdminToken(t *testing.T) {
	_, mock, handler := newOrderHarness(t)
	noAdmin := requestOrder(handler, http.MethodGet, "/api/orders/details", "", "")
	if noAdmin.Code != http.StatusUnauthorized {
		t.Fatalf("details without admin status = %d, want 401", noAdmin.Code)
	}
	token := orderToken(t, jwt.MapClaims{"id": float64(1), "is_admin": true})

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders ORDER BY created_at DESC")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "total_amount", "status"}).AddRow(55, 7, "25.00", "pending"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT product_id, quantity, price FROM order_items WHERE order_id = $1")).
		WithArgs(55).
		WillReturnRows(sqlmock.NewRows([]string{"product_id", "quantity", "price"}).AddRow(10, 2, "12.50"))
	if response := requestOrder(handler, http.MethodGet, "/api/orders", "", ""); response.Code != http.StatusOK {
		t.Fatalf("GET /api/orders status = %d; body=%s", response.Code, response.Body)
	}

	mock.ExpectQuery(`(?s)SELECT\s+o\.id AS order_id.*FROM orders o.*ORDER BY o\.created_at DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"order_id", "created_at", "total_amount", "user_id", "user_name", "user_email", "items"}).
			AddRow(55, time.Unix(1, 0).UTC(), "25.00", 7, "Customer", "customer@example.test", `[{"product_id":10}]`))
	if response := requestOrder(handler, http.MethodGet, "/api/orders/details", "", token); response.Code != http.StatusOK {
		t.Fatalf("GET /api/orders/details status = %d; body=%s", response.Code, response.Body)
	}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM orders WHERE user_id = $1 ORDER BY created_at DESC")).
		WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "total_amount", "status"}).AddRow(55, 7, "25.00", "pending"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT product_id, quantity, price FROM order_items WHERE order_id = $1")).
		WithArgs(55).
		WillReturnRows(sqlmock.NewRows([]string{"product_id", "quantity", "price"}).AddRow(10, 2, "12.50"))
	if response := requestOrder(handler, http.MethodGet, "/api/orders/user/7", "", ""); response.Code != http.StatusOK {
		t.Fatalf("GET /api/orders/user/7 status = %d; body=%s", response.Code, response.Body)
	}

	mock.ExpectExec(regexp.QuoteMeta("UPDATE orders SET status = $1 WHERE id = $2")).
		WithArgs("shipped", "55").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if response := requestOrder(handler, http.MethodPut, "/api/orders/55/status", `{"status":"shipped"}`, token); response.Code != http.StatusOK {
		t.Fatalf("PUT /api/orders/55/status status = %d; body=%s", response.Code, response.Body)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}
