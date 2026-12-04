package commerce_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestCatalogRoutesPreserveMountedReadContracts(t *testing.T) {
	h := newCartHarness(t)

	cartExpectedQuery(h.mock, `
		SELECT p.*, v.legal_name AS vendor_name, v.company_name
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'approved'
		ORDER BY p.created_at DESC
		LIMIT 200
	`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status", "vendor_name", "company_name"}).
			AddRow(11, "Desk lamp", "approved", "Seller LLC", "Seller"))
	list := h.request(t, http.MethodGet, "/api/products", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"vendor_name":"Seller LLC"`) {
		t.Fatalf("GET /api/products = %d %s", list.Code, list.Body)
	}

	cartExpectedQuery(h.mock, `
		SELECT p.*, v.legal_name AS vendor_name
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'approved'
		AND LOWER(p.name) LIKE $1
		AND LOWER(p.category) = $2
		AND p.price >= $3
		AND p.price <= $4
		AND p.is_hot_deal = true
	`).
		WithArgs("%lamp%", "lighting", "5", "75").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "category", "price", "is_hot_deal", "vendor_name"}).
			AddRow(11, "Desk lamp", "Lighting", "25.00", true, "Seller LLC"))
	search := h.request(t, http.MethodGet,
		"/api/products/search/?name=Lamp&category=Lighting&minPrice=5&maxPrice=75&is_hot_deal=true", "")
	if search.Code != http.StatusOK || !strings.Contains(search.Body.String(), `"is_hot_deal":true`) {
		t.Fatalf("GET /api/products/search = %d %s", search.Code, search.Body)
	}

	cartExpectedQuery(h.mock, `
		SELECT c.*, COUNT(p.id)::int AS product_count
		FROM categories c
		LEFT JOIN products p ON c.name = p.category
		GROUP BY c.id
		ORDER BY c.id ASC
	`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "product_count"}).
			AddRow(2, "Lighting", 4))
	categories := h.request(t, http.MethodGet, "/api/products/categories/", "")
	if categories.Code != http.StatusOK ||
		!strings.Contains(categories.Body.String(), `"product_count":4`) {
		t.Fatalf("GET /api/products/categories = %d %s", categories.Code, categories.Body)
	}

	cartExpectedQuery(h.mock, `
		SELECT
			p.*,
			v.id AS vendor_id,
			COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name,
			COALESCE(v.email, '') AS vendor_email,
			COALESCE(v.shipping_rate, 0) AS shipping_rate
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.id = $1 AND p.status = 'approved'
		LIMIT 1
	`).
		WithArgs(float64(11)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "vendor_id", "vendor_name", "vendor_email", "shipping_rate"}).
			AddRow(11, "Desk lamp", 3, "Seller LLC", "seller@example.test", "4.50"))
	detail := h.request(t, http.MethodGet, "/api/products/11/", "")
	if detail.Code != http.StatusOK ||
		!strings.Contains(detail.Body.String(), `"vendor_email":"seller@example.test"`) ||
		strings.HasPrefix(strings.TrimSpace(detail.Body.String()), "[") {
		t.Fatalf("GET /api/products/11 = %d %s", detail.Code, detail.Body)
	}
}

func TestCatalogListAndCategoryRootSlashRoutesAreMounted(t *testing.T) {
	t.Run("product list", func(t *testing.T) {
		h := newCartHarness(t)
		query := `
			SELECT p.*, v.legal_name AS vendor_name, v.company_name
			FROM products p
			LEFT JOIN vendors v ON p.vendor_id = v.id
			WHERE p.status = 'approved'
			ORDER BY p.created_at DESC
			LIMIT 200
		`
		for i := 0; i < 2; i++ {
			cartExpectedQuery(h.mock, query).WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
		}
		for _, path := range []string{"/api/products", "/api/products/"} {
			response := h.request(t, http.MethodGet, path, "")
			if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != "[]" {
				t.Fatalf("GET %s = %d %s, want 200 []", path, response.Code, response.Body)
			}
		}
	})
	t.Run("product detail validation and not found", func(t *testing.T) {
		h := newCartHarness(t)
		invalid := h.request(t, http.MethodGet, "/api/products/not-a-number", "")
		cartAssertJSON(t, invalid, http.StatusBadRequest, map[string]any{"error": "Invalid product id"})

		cartExpectedQuery(h.mock, `
			SELECT
				p.*,
				v.id AS vendor_id,
				COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name,
				COALESCE(v.email, '') AS vendor_email,
				COALESCE(v.shipping_rate, 0) AS shipping_rate
			FROM products p
			LEFT JOIN vendors v ON p.vendor_id = v.id
			WHERE p.id = $1 AND p.status = 'approved'
			LIMIT 1
		`).
			WithArgs(float64(999)).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
		missing := h.request(t, http.MethodGet, "/api/products/999", "")
		cartAssertJSON(t, missing, http.StatusNotFound, map[string]any{
			"error": "Product not found or not available",
		})
	})
}

func TestCatalogSearchAndListUseSearchLimiter(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	blocked := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "search blocked", http.StatusTooManyRequests)
		})
	}
	service, err := commerce.NewServiceWithLimiters(db, commerce.ServiceLimiters{Search: blocked})
	if err != nil {
		t.Fatalf("create commerce service: %v", err)
	}
	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	defer server.Close()
	t.Cleanup(func() {
		mock.ExpectClose()
		if err := db.Close(); err != nil {
			t.Errorf("close SQL mock: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet database expectations: %v", err)
		}
	})

	for _, path := range []string{"/api/products", "/api/products/search"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatalf("read GET %s response: %v", path, readErr)
		}
		if response.StatusCode != http.StatusTooManyRequests {
			t.Errorf("GET %s status = %d, want 429; body=%s", path, response.StatusCode, body)
		}
	}
}

func TestCatalogSearchDatabaseFailureKeepsExpressErrorShape(t *testing.T) {
	h := newCartHarness(t)
	h.mock.ExpectQuery(regexp.QuoteMeta(strings.Join(strings.Fields(`
		SELECT p.*, v.legal_name AS vendor_name
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'approved'
	`), " "))).
		WillReturnError(errors.New("database unavailable"))

	response := h.request(t, http.MethodGet, "/api/products/search", "")
	cartAssertJSON(t, response, http.StatusInternalServerError, map[string]any{
		"error": "Failed to search/filter",
	})
}
