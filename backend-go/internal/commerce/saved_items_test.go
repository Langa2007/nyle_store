package commerce

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

type savedItemsHarness struct {
	db     *sql.DB
	mock   sqlmock.Sqlmock
	server *httptest.Server
}

func newSavedItemsHarness(t *testing.T) savedItemsHarness {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	t.Cleanup(func() {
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
	service, err := NewService(db)
	if err != nil {
		t.Fatalf("create commerce service: %v", err)
	}
	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	t.Cleanup(server.Close)
	return savedItemsHarness{
		db:     db,
		mock:   mock,
		server: server,
	}
}

func (h savedItemsHarness) request(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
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
	response := httptest.NewRecorder()
	httpResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer httpResponse.Body.Close()
	response.Code = httpResponse.StatusCode
	if _, err := io.Copy(response.Body, httpResponse.Body); err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return response
}

func expectedQuery(mock sqlmock.Sqlmock, query string) *sqlmock.ExpectedQuery {
	return mock.ExpectQuery(regexp.QuoteMeta(strings.Join(strings.Fields(query), " ")))
}

func expectedExec(mock sqlmock.Sqlmock, query string) *sqlmock.ExpectedExec {
	return mock.ExpectExec(regexp.QuoteMeta(strings.Join(strings.Fields(query), " ")))
}

func assertJSON(t *testing.T, response *httptest.ResponseRecorder, status int, expected map[string]any) {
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

func TestWishlistRoutesAreMountedAndPreserveUserSessionContracts(t *testing.T) {
	t.Run("GET filters returned products and responds with items count", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		expectedQuery(h.mock, `SELECT w.id AS wishlist_id, w.product_id, w.created_at AS wished_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM wishlist_items w
		INNER JOIN products p ON p.id = w.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE w.session_id = $1 AND p.status = 'approved'
		ORDER BY w.created_at DESC`).WithArgs("anonymous-session").WillReturnRows(
			sqlmock.NewRows([]string{"wishlist_id", "product_id", "wished_at", "name", "vendor_name"}).
				AddRow(31, 7, "2026-12-01T10:00:00Z", "Product seven", "Seller"),
		)

		response := h.request(t, http.MethodGet, "/api/wishlist?session_id=anonymous-session", "")
		assertJSON(t, response, http.StatusOK, map[string]any{"count": float64(1)})
		var body struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Items) != 1 || body.Items[0]["wishlist_id"] != float64(31) {
			t.Fatalf("items = %#v, want wishlist item 31", body.Items)
		}
	})

	t.Run("POST toggle creates a session item and reports count", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT id FROM wishlist_items WHERE session_id = $1 AND product_id = $2 LIMIT 1",
		)).WithArgs("s-1", int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		expectedExec(h.mock,
			"INSERT INTO wishlist_items (session_id, product_id, created_at, updated_at)\n\t\t\t\tVALUES ($1, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		).WithArgs("s-1", int64(9)).WillReturnResult(sqlmock.NewResult(1, 1))
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT COUNT(*)::int AS count FROM wishlist_items AS i WHERE i.session_id = $1",
		)).WithArgs("s-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

		response := h.request(t, http.MethodPost, "/api/wishlist/toggle", `{"session_id":"s-1","product_id":9}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "wishlisted": true, "count": float64(1)})
	})

	t.Run("POST toggle removes an existing user item", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT id FROM wishlist_items WHERE user_id::text = $1 AND product_id = $2 LIMIT 1",
		)).WithArgs("user-toggle-off", int64(9)).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(12))
		expectedExec(h.mock,
			"DELETE FROM wishlist_items WHERE user_id::text = $1 AND product_id = $2",
		).WithArgs("user-toggle-off", int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT COUNT(*)::int AS count FROM wishlist_items AS i WHERE i.user_id::text = $1",
		)).WithArgs("user-toggle-off").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		response := h.request(t, http.MethodPost, "/api/wishlist/toggle", `{"user_id":"user-toggle-off","product_id":9}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "wishlisted": false, "count": float64(0)})
	})

	t.Run("POST toggle preserves JavaScript numeric boolean coercion", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT id FROM wishlist_items WHERE session_id = $1 AND product_id = $2 LIMIT 1",
		)).WithArgs("s-bool", int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		expectedExec(h.mock,
			"INSERT INTO wishlist_items (session_id, product_id, created_at, updated_at)\n\t\t\t\tVALUES ($1, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		).WithArgs("s-bool", int64(1)).WillReturnResult(sqlmock.NewResult(1, 1))
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT COUNT(*)::int AS count FROM wishlist_items AS i WHERE i.session_id = $1",
		)).WithArgs("s-bool").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

		response := h.request(t, http.MethodPost, "/api/wishlist/toggle", `{"session_id":"s-bool","product_id":true}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "wishlisted": true, "count": float64(1)})
	})

	t.Run("DELETE item uses user ownership and returns remaining count", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(regexp.QuoteMeta(
			"DELETE FROM wishlist_items WHERE user_id::text = $1 AND product_id = $2",
		)).WithArgs("user-3", int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
		h.mock.ExpectQuery(regexp.QuoteMeta(
			"SELECT COUNT(*)::int AS count FROM wishlist_items AS i WHERE i.user_id::text = $1",
		)).WithArgs("user-3").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		response := h.request(t, http.MethodDelete, "/api/wishlist/items/12?user_id=user-3", "")
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "count": float64(0)})
	})

	t.Run("POST sync transfers session items and returns approved items", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(`(?s)INSERT INTO wishlist_items .*SELECT \(SELECT id FROM users WHERE id::text = \$1\), w\.product_id.*FROM wishlist_items w.*WHERE w\.session_id = \$2.*ON CONFLICT`).
			WithArgs("user-7", "s-7").WillReturnResult(sqlmock.NewResult(0, 2))
		h.mock.ExpectExec(regexp.QuoteMeta("DELETE FROM wishlist_items WHERE session_id = $1")).
			WithArgs("s-7").WillReturnResult(sqlmock.NewResult(0, 2))
		expectedQuery(h.mock, `SELECT w.id AS wishlist_id, w.product_id, w.created_at AS wished_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM wishlist_items w
		INNER JOIN products p ON p.id = w.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE w.user_id::text = $1 AND p.status = 'approved'
		ORDER BY w.created_at DESC`).WithArgs("user-7").WillReturnRows(
			sqlmock.NewRows([]string{"wishlist_id", "product_id", "vendor_name"}),
		)

		response := h.request(t, http.MethodPost, "/api/wishlist/sync", `{"user_id":"user-7","session_id":"s-7"}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "count": float64(0)})
	})

	t.Run("POST sync preserves guest rows when user insertion fails", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(`(?s)INSERT INTO wishlist_items .*SELECT \(SELECT id FROM users WHERE id::text = \$1\), w\.product_id.*WHERE w\.session_id = \$2`).
			WithArgs("missing-user", "s-10").
			WillReturnError(errors.New("wishlist owner constraint violation"))

		response := h.request(t, http.MethodPost, "/api/wishlist/sync", `{"user_id":"missing-user","session_id":"s-10"}`)
		assertJSON(t, response, http.StatusInternalServerError, map[string]any{"error": "Failed to sync wishlist"})
	})
}

func TestRecentlyViewedRoutesAreMountedAndPreserveUserSessionContracts(t *testing.T) {
	t.Run("GET supports limit and returns count", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		expectedQuery(h.mock, `SELECT rv.id AS recently_viewed_id, rv.product_id, rv.viewed_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM recently_viewed_items rv
		INNER JOIN products p ON p.id = rv.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE rv.user_id::text = $1 AND p.status = 'approved'
		ORDER BY rv.viewed_at DESC
		LIMIT $2`).WithArgs("user-4", 2).WillReturnRows(
			sqlmock.NewRows([]string{"recently_viewed_id", "product_id", "vendor_name"}).
				AddRow(8, 3, "Seller"),
		)
		expectedQuery(h.mock,
			"SELECT COUNT(*)::int AS count FROM recently_viewed_items AS i WHERE i.user_id::text = $1",
		).WithArgs("user-4").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))

		response := h.request(t, http.MethodGet, "/api/recently-viewed?user_id=user-4&limit=2", "")
		assertJSON(t, response, http.StatusOK, map[string]any{"count": float64(5)})
	})

	t.Run("GET passes negative limit through to the database error contract", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		expectedQuery(h.mock, `SELECT rv.id AS recently_viewed_id, rv.product_id, rv.viewed_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM recently_viewed_items rv
		INNER JOIN products p ON p.id = rv.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE rv.user_id::text = $1 AND p.status = 'approved'
		ORDER BY rv.viewed_at DESC
		LIMIT $2`).WithArgs("user-negative-limit", -1).
			WillReturnError(errors.New("LIMIT must not be negative"))

		response := h.request(t, http.MethodGet, "/api/recently-viewed?user_id=user-negative-limit&limit=-1", "")
		assertJSON(t, response, http.StatusInternalServerError, map[string]any{
			"error": "Failed to fetch recently viewed items",
		})
	})

	t.Run("POST tracks session item, trims history and reports count", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(`(?s)INSERT INTO recently_viewed_items .*VALUES \(\$1, \$2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP\).*ON CONFLICT \(session_id, product_id\)`).
			WithArgs("s-8", int64(21)).WillReturnResult(sqlmock.NewResult(1, 1))
		h.mock.ExpectExec(`(?s)DELETE FROM recently_viewed_items .*WHERE session_id = \$1.*ORDER BY viewed_at DESC.*OFFSET \$2`).
			WithArgs("s-8", 24).WillReturnResult(sqlmock.NewResult(0, 0))
		expectedQuery(h.mock,
			"SELECT COUNT(*)::int AS count FROM recently_viewed_items AS i WHERE i.session_id = $1",
		).WithArgs("s-8").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

		response := h.request(t, http.MethodPost, "/api/recently-viewed", `{"session_id":"s-8","product_id":21}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "count": float64(1)})
	})

	t.Run("DELETE clears only the selected user history", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(regexp.QuoteMeta("DELETE FROM recently_viewed_items WHERE user_id::text = $1")).
			WithArgs("user-9").WillReturnResult(sqlmock.NewResult(0, 3))

		response := h.request(t, http.MethodDelete, "/api/recently-viewed?user_id=user-9", "")
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "count": float64(0)})
		var body struct {
			Items []any `json:"items"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Items == nil || len(body.Items) != 0 {
			t.Fatalf("items = %#v, want empty array", body.Items)
		}
	})

	t.Run("POST sync merges, trims, and returns user history", func(t *testing.T) {
		h := newSavedItemsHarness(t)
		h.mock.ExpectExec(`(?s)INSERT INTO recently_viewed_items .*SELECT \(SELECT id FROM users WHERE id::text = \$1\), rv\.product_id, rv\.viewed_at.*WHERE rv\.session_id = \$2.*ON CONFLICT`).
			WithArgs("user-2", "s-2").WillReturnResult(sqlmock.NewResult(0, 1))
		h.mock.ExpectExec(regexp.QuoteMeta("DELETE FROM recently_viewed_items WHERE session_id = $1")).
			WithArgs("s-2").WillReturnResult(sqlmock.NewResult(0, 1))
		h.mock.ExpectExec(`(?s)DELETE FROM recently_viewed_items .*WHERE user_id::text = \$1.*OFFSET \$2`).
			WithArgs("user-2", 24).WillReturnResult(sqlmock.NewResult(0, 0))
		expectedQuery(h.mock, `SELECT rv.id AS recently_viewed_id, rv.product_id, rv.viewed_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM recently_viewed_items rv
		INNER JOIN products p ON p.id = rv.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE rv.user_id::text = $1 AND p.status = 'approved'
		ORDER BY rv.viewed_at DESC
		LIMIT $2`).WithArgs("user-2", 8).WillReturnRows(sqlmock.NewRows([]string{"recently_viewed_id", "product_id"}))
		expectedQuery(h.mock,
			"SELECT COUNT(*)::int AS count FROM recently_viewed_items AS i WHERE i.user_id::text = $1",
		).WithArgs("user-2").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		response := h.request(t, http.MethodPost, "/api/recently-viewed/sync", `{"user_id":"user-2","session_id":"s-2"}`)
		assertJSON(t, response, http.StatusOK, map[string]any{"success": true, "count": float64(0)})
	})
}

func TestSavedItemRoutesValidateActorAndProductIDs(t *testing.T) {
	h := newSavedItemsHarness(t)

	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{method: http.MethodGet, path: "/api/wishlist", want: "user_id or session_id is required"},
		{method: http.MethodPost, path: "/api/wishlist/toggle", body: `{"session_id":"s","product_id":0}`, want: "Valid product_id is required"},
		{method: http.MethodPost, path: "/api/recently-viewed", body: `{"user_id":"u","product_id":-2}`, want: "Valid product_id is required"},
		{method: http.MethodPost, path: "/api/recently-viewed/sync", body: `{"user_id":"u"}`, want: "user_id and session_id are required"},
	} {
		response := h.request(t, test.method, test.path, test.body)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s %s status = %d, want 400", test.method, test.path, response.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Errorf("%s %s invalid JSON: %v", test.method, test.path, err)
			continue
		}
		if body["error"] != test.want {
			t.Errorf("%s %s error = %q, want %q", test.method, test.path, body["error"], test.want)
		}
	}
}
