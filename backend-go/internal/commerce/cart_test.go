package commerce_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

type cartHarness struct {
	db     *sql.DB
	mock   sqlmock.Sqlmock
	server *httptest.Server
}

func newCartHarness(t *testing.T) cartHarness {
	return newCartHarnessWithLimiter(t, nil)
}

func newCartHarnessWithLimiter(t *testing.T, limiter commerce.Middleware) cartHarness {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	service, err := commerce.NewService(db, limiter)
	if err != nil {
		t.Fatalf("create commerce service: %v", err)
	}
	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	t.Cleanup(func() {
		server.Close()
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet database expectations: %v", err)
		}
		mock.ExpectClose()
		if err := db.Close(); err != nil {
			t.Errorf("close SQL mock: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet close expectation: %v", err)
		}
	})
	return cartHarness{db: db, mock: mock, server: server}
}

func (h cartHarness) request(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	request, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		t.Fatalf("create %s request: %v", method, err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	recorder := httptest.NewRecorder()
	recorder.Code = response.StatusCode
	if _, err := io.Copy(recorder.Body, response.Body); err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return recorder
}

func cartExpectedQuery(mock sqlmock.Sqlmock, query string) *sqlmock.ExpectedQuery {
	return mock.ExpectQuery(regexp.QuoteMeta(strings.Join(strings.Fields(query), " ")))
}

func cartExpectedExec(mock sqlmock.Sqlmock, query string) *sqlmock.ExpectedExec {
	return mock.ExpectExec(regexp.QuoteMeta(strings.Join(strings.Fields(query), " ")))
}

func cartAssertJSON(t *testing.T, response *httptest.ResponseRecorder, status int, expected map[string]any) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, status, response.Body.String())
	}
	if expected == nil {
		return
	}
	var actual map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatalf("decode response JSON: %v", err)
	}
	for key, value := range expected {
		if actual[key] != value {
			t.Errorf("response[%q] = %#v, want %#v", key, actual[key], value)
		}
	}
}

func TestCartGetRouteResolvesUserCartAndReturnsProductFields(t *testing.T) {
	h := newCartHarness(t)
	cartExpectedQuery(h.mock, "SELECT id::text FROM users WHERE id::text = $1 LIMIT 1").
		WithArgs("user-7").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("user-7"))
	cartExpectedQuery(h.mock, "SELECT id FROM cart WHERE user_id = $1 LIMIT 1").
		WithArgs("user-7").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(4))
	cartExpectedQuery(h.mock, `SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci
		LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1`).
		WithArgs(4).
		WillReturnRows(sqlmock.NewRows([]string{"id", "product_id", "quantity", "name", "price", "image_url"}).
			AddRow(19, 3, 2, "Widget", "12.50", "widget.png"))

	response := h.request(t, http.MethodGet, "/api/cart?user_id=user-7", "")
	cartAssertJSON(t, response, http.StatusOK, map[string]any{"cart_id": float64(4)})
	if !strings.Contains(response.Body.String(), `"name":"Widget"`) ||
		!strings.Contains(response.Body.String(), `"image_url":"widget.png"`) {
		t.Fatalf("unexpected cart item response: %s", response.Body)
	}
}

func TestCartUnknownUserFallsBackToUnmodifiedSessionID(t *testing.T) {
	h := newCartHarness(t)
	cartExpectedQuery(h.mock, "SELECT id::text FROM users WHERE id::text = $1 LIMIT 1").
		WithArgs("unknown-user").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	cartExpectedQuery(h.mock, "SELECT id FROM cart WHERE session_id = $1 LIMIT 1").
		WithArgs(" session-raw ").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(13))
	cartExpectedQuery(h.mock, `SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci
		LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1`).
		WithArgs(13).
		WillReturnRows(sqlmock.NewRows([]string{"id", "product_id", "quantity", "name", "price", "image_url"}))

	response := h.request(t, http.MethodGet,
		"/api/cart?user_id=%20unknown-user%20&session_id=%20session-raw%20", "")
	cartAssertJSON(t, response, http.StatusOK, map[string]any{"cart_id": float64(13)})
	if !strings.Contains(response.Body.String(), `"items":[]`) {
		t.Fatalf("cart response should contain an empty items array: %s", response.Body)
	}
}

func TestCartAddRouteCreatesUserCartAndAddsItem(t *testing.T) {
	h := newCartHarness(t)
	cartExpectedQuery(h.mock, "SELECT id::text FROM users WHERE id::text = $1 LIMIT 1").
		WithArgs("user-8").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("user-8"))
	cartExpectedQuery(h.mock, "SELECT id FROM cart WHERE user_id = $1 LIMIT 1").
		WithArgs("user-8").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	h.mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO cart(user_id) VALUES($1) RETURNING id")).
		WithArgs("user-8").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(5))
	cartExpectedQuery(h.mock, "SELECT id, quantity FROM cart_items WHERE cart_id = $1 AND product_id = $2").
		WithArgs(5, int64(11)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "quantity"}))
	cartExpectedExec(h.mock, "INSERT INTO cart_items(cart_id, product_id, quantity) VALUES($1,$2,$3)").
		WithArgs(5, int64(11), int64(2)).
		WillReturnResult(sqlmock.NewResult(20, 1))
	cartExpectedQuery(h.mock, `SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"id", "product_id", "quantity", "name", "price", "image_url"}).
			AddRow(20, 11, 2, "Lamp", "8.00", "lamp.png"))
	cartExpectedExec(h.mock, "UPDATE cart SET updated_at = now() WHERE id = $1").
		WithArgs(5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	response := h.request(t, http.MethodPost, "/api/cart/items",
		`{"user_id":"user-8","product_id":11,"quantity":2}`)
	cartAssertJSON(t, response, http.StatusOK, map[string]any{"cart_id": float64(5)})
	if !strings.Contains(response.Body.String(), `"product_id":11`) {
		t.Fatalf("cart response missing product 11: %s", response.Body)
	}
}

func TestCartAddRouteIncrementsExistingItemQuantity(t *testing.T) {
	h := newCartHarness(t)
	cartExpectedQuery(h.mock, "SELECT id FROM cart WHERE session_id = $1 LIMIT 1").
		WithArgs("session-2").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	cartExpectedQuery(h.mock, "SELECT id, quantity FROM cart_items WHERE cart_id = $1 AND product_id = $2").
		WithArgs(8, int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "quantity"}).AddRow(44, 3))
	cartExpectedExec(h.mock, "UPDATE cart_items SET quantity = $1 WHERE id = $2").
		WithArgs(int64(5), 44).
		WillReturnResult(sqlmock.NewResult(0, 1))
	cartExpectedQuery(h.mock, `SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1`).
		WithArgs(8).
		WillReturnRows(sqlmock.NewRows([]string{"id", "product_id", "quantity", "name", "price", "image_url"}).
			AddRow(44, 12, 5, "Book", "4.00", "book.png"))
	cartExpectedExec(h.mock, "UPDATE cart SET updated_at = now() WHERE id = $1").
		WithArgs(8).
		WillReturnResult(sqlmock.NewResult(0, 1))

	response := h.request(t, http.MethodPost, "/api/cart/items",
		`{"session_id":"session-2","product_id":12,"quantity":2}`)
	cartAssertJSON(t, response, http.StatusOK, map[string]any{"cart_id": float64(8)})
	if !strings.Contains(response.Body.String(), `"quantity":5`) {
		t.Fatalf("cart response missing incremented quantity: %s", response.Body)
	}
}

func TestCartUpdateAndDeleteItemRoutesAreMounted(t *testing.T) {
	t.Run("update rejects quantities below one", func(t *testing.T) {
		h := newCartHarness(t)
		response := h.request(t, http.MethodPut, "/api/cart/items/44", `{"quantity":0}`)
		cartAssertJSON(t, response, http.StatusBadRequest, map[string]any{"error": "quantity must be >= 1"})
	})
	t.Run("update changes item quantity", func(t *testing.T) {
		h := newCartHarness(t)
		cartExpectedExec(h.mock, "UPDATE cart_items SET quantity = $1 WHERE id = $2").
			WithArgs(int64(4), "44").
			WillReturnResult(sqlmock.NewResult(0, 1))
		response := h.request(t, http.MethodPut, "/api/cart/items/44", `{"quantity":4}`)
		cartAssertJSON(t, response, http.StatusOK, map[string]any{"ok": true})
	})
	t.Run("delete removes the requested item", func(t *testing.T) {
		h := newCartHarness(t)
		cartExpectedExec(h.mock, "DELETE FROM cart_items WHERE id = $1").
			WithArgs("44").
			WillReturnResult(sqlmock.NewResult(0, 1))
		response := h.request(t, http.MethodDelete, "/api/cart/items/44", "")
		cartAssertJSON(t, response, http.StatusOK, map[string]any{"ok": true})
	})
}

func TestCartSyncReplacesSessionItemsAndReturnsJoinedRows(t *testing.T) {
	h := newCartHarness(t)
	cartExpectedQuery(h.mock, "SELECT id FROM cart WHERE session_id = $1 LIMIT 1").
		WithArgs("session-sync").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	cartExpectedExec(h.mock, "DELETE FROM cart_items WHERE cart_id = $1").
		WithArgs(9).
		WillReturnResult(sqlmock.NewResult(0, 2))
	cartExpectedExec(h.mock, "INSERT INTO cart_items(cart_id, product_id, quantity) VALUES($1,$2,$3)").
		WithArgs(9, int64(7), int64(3)).
		WillReturnResult(sqlmock.NewResult(50, 1))
	cartExpectedExec(h.mock, "UPDATE cart SET updated_at = now() WHERE id = $1").
		WithArgs(9).
		WillReturnResult(sqlmock.NewResult(0, 1))
	cartExpectedQuery(h.mock, `SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1`).
		WithArgs(9).
		WillReturnRows(sqlmock.NewRows([]string{"id", "product_id", "quantity", "name", "price", "image_url"}).
			AddRow(50, 7, 3, "Mug", "6.25", "mug.png"))

	response := h.request(t, http.MethodPost, "/api/cart/sync",
		`{"session_id":"session-sync","items":[{"product_id":7,"quantity":3}]}`)
	cartAssertJSON(t, response, http.StatusOK, map[string]any{"cart_id": float64(9)})
	if !strings.Contains(response.Body.String(), `"name":"Mug"`) {
		t.Fatalf("cart response missing joined product: %s", response.Body)
	}
}

func TestCartRoutesReturnBadRequestForMissingProductID(t *testing.T) {
	h := newCartHarness(t)
	response := h.request(t, http.MethodPost, "/api/cart/items", `{"session_id":"session-1"}`)
	cartAssertJSON(t, response, http.StatusBadRequest, map[string]any{"error": "product_id required"})
}

func TestCartMutationRoutesUseInjectedLimiter(t *testing.T) {
	limiter := platform.NewRateLimiter(1, time.Hour, "cart limit reached")
	h := newCartHarnessWithLimiter(t, limiter.Middleware)
	first := h.request(t, http.MethodPut, "/api/cart/items/44", `{"quantity":0}`)
	cartAssertJSON(t, first, http.StatusBadRequest, map[string]any{"error": "quantity must be >= 1"})
	second := h.request(t, http.MethodPost, "/api/cart/items", `{"product_id":8}`)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second mutation status = %d, want 429; body=%s", second.Code, second.Body)
	}
}
