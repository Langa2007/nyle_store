package commerce_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestCustomerCatalogToOrderPostgresJourneyAndStockLocking(t *testing.T) {
	databaseURL, ok := os.LookupEnv("NYLE_TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("NYLE_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adminDB, err := platform.OpenDatabase(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to isolated order test database: %v", err)
	}
	defer adminDB.Close()

	schema := fmt.Sprintf("orders_it_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create isolated order schema: %v", err)
	}
	defer func() {
		if _, err := adminDB.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop isolated order schema: %v", err)
		}
	}()

	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := platform.OpenDatabase(ctx, parsed.String())
	if err != nil {
		t.Fatalf("connect to isolated order schema: %v", err)
	}
	defer db.Close()

	statements := []string{
		`CREATE TABLE users (
			id SERIAL PRIMARY KEY, name TEXT, email TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL
		)`,
		`CREATE TABLE vendors (
			id SERIAL PRIMARY KEY, legal_name TEXT, company_name TEXT
		)`,
		`CREATE TABLE products (
			id SERIAL PRIMARY KEY, name TEXT NOT NULL, price NUMERIC(10,2) NOT NULL,
			stock INTEGER NOT NULL, vendor_id INTEGER, status TEXT NOT NULL,
			image TEXT, image_url TEXT, category TEXT, created_at TIMESTAMP DEFAULT NOW()
		)`,
		`CREATE TABLE orders (
			id SERIAL PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id),
			total_amount NUMERIC(10,2) NOT NULL, shipping_location_id INTEGER,
			shipping_address TEXT, status TEXT NOT NULL DEFAULT 'pending',
			created_at TIMESTAMP NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE order_items (
			id SERIAL PRIMARY KEY, order_id INTEGER NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
			product_id INTEGER NOT NULL REFERENCES products(id), vendor_id INTEGER,
			quantity INTEGER NOT NULL, price NUMERIC(10,2) NOT NULL
		)`,
		`INSERT INTO users (id, name, email, password)
		 VALUES (42, 'Customer', 'customer@example.test', 'unused')`,
		`INSERT INTO products (id, name, price, stock, status, image)
		 VALUES (10, 'Desk lamp', 25.00, 3, 'approved', 'lamp.png')`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("initialize isolated order schema: %v", err)
		}
	}

	authService, err := auth.NewService(db, config.Config{
		JWTSecret:        orderJWTSecret,
		JWTRefreshSecret: "commerce-order-refresh-test-secret",
		JWTExpires:       "1h",
	}, auth.Limiters{}, nil)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	catalogService, err := commerce.NewService(db)
	if err != nil {
		t.Fatalf("create catalog service: %v", err)
	}
	orderService, err := commerce.NewOrderService(db, authService.UserAuth, authService.VerifyAdmin, nil)
	if err != nil {
		t.Fatalf("create order service: %v", err)
	}
	server := httptest.NewServer(platform.NewHandler(config.Config{}, authService, catalogService, orderService))
	defer server.Close()

	catalogResponse, err := server.Client().Get(server.URL + "/api/products")
	if err != nil {
		t.Fatalf("request catalog: %v", err)
	}
	if catalogResponse.StatusCode != http.StatusOK {
		t.Fatalf("catalog status = %d, want 200", catalogResponse.StatusCode)
	}
	var catalog []map[string]any
	if err := json.NewDecoder(catalogResponse.Body).Decode(&catalog); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	catalogResponse.Body.Close()
	if len(catalog) != 1 || catalog[0]["name"] != "Desk lamp" {
		t.Fatalf("catalog response = %#v", catalog)
	}

	token := orderToken(t, jwt.MapClaims{"id": float64(42), "role": "user"})
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			request, err := http.NewRequest(http.MethodPost, server.URL+"/api/customer/orders",
				bytes.NewBufferString(`{"product_id":10,"quantity":2}`))
			if err != nil {
				t.Errorf("create order request: %v", err)
				return
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+token)
			response, err := server.Client().Do(request)
			if err != nil {
				t.Errorf("create concurrent order: %v", err)
				return
			}
			response.Body.Close()
			statuses <- response.StatusCode
		}()
	}
	close(start)
	workers.Wait()
	close(statuses)

	var created int
	var rejected int
	for status := range statuses {
		switch status {
		case http.StatusCreated:
			created++
		case http.StatusInternalServerError:
			rejected++
		default:
			t.Errorf("concurrent order status = %d, want 201 or 500", status)
		}
	}
	if created != 1 || rejected != 1 {
		t.Fatalf("concurrent orders created/rejected = %d/%d, want 1/1", created, rejected)
	}

	var remainingStock int
	if err := db.QueryRowContext(ctx, "SELECT stock FROM products WHERE id = 10").Scan(&remainingStock); err != nil {
		t.Fatalf("read remaining stock: %v", err)
	}
	if remainingStock != 1 {
		t.Fatalf("remaining stock = %d, want 1", remainingStock)
	}
	var orderCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM orders").Scan(&orderCount); err != nil {
		t.Fatalf("count persisted orders: %v", err)
	}
	if orderCount != 1 {
		t.Fatalf("persisted order count = %d, want 1", orderCount)
	}

	listResponse, err := server.Client().Get(server.URL + "/api/customer/orders?user_id=42")
	if err != nil {
		t.Fatalf("request customer order list: %v", err)
	}
	if listResponse.StatusCode != http.StatusOK {
		t.Fatalf("customer order list status = %d, want 200", listResponse.StatusCode)
	}
	var orders []map[string]any
	if err := json.NewDecoder(listResponse.Body).Decode(&orders); err != nil {
		t.Fatalf("decode customer order list: %v", err)
	}
	listResponse.Body.Close()
	if len(orders) != 1 {
		t.Fatalf("customer order list contains %d orders, want 1", len(orders))
	}
	orderID := strconv.FormatFloat(orders[0]["id"].(float64), 'f', 0, 64)

	detailRequest, err := http.NewRequest(http.MethodGet, server.URL+"/api/orders/"+orderID, nil)
	if err != nil {
		t.Fatalf("create order detail request: %v", err)
	}
	detailRequest.Header.Set("Authorization", "Bearer "+token)
	detailResponse, err := server.Client().Do(detailRequest)
	if err != nil {
		t.Fatalf("request order detail: %v", err)
	}
	if detailResponse.StatusCode != http.StatusOK {
		t.Fatalf("order detail status = %d, want 200", detailResponse.StatusCode)
	}
	var detail struct {
		Order map[string]any   `json:"order"`
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatalf("decode order detail: %v", err)
	}
	detailResponse.Body.Close()
	if detail.Order["user_id"] != float64(42) || len(detail.Items) != 1 ||
		detail.Items[0]["name"] != "Desk lamp" || detail.Items[0]["quantity"] != float64(2) {
		t.Fatalf("order detail does not match persisted purchase: %+v", detail)
	}

	_, err = db.ExecContext(ctx, `
		CREATE FUNCTION reject_order_item_insert() RETURNS trigger
		LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'simulated order item failure';
		END;
		$$;
		CREATE TRIGGER reject_order_item_insert
		BEFORE INSERT ON order_items
		FOR EACH ROW EXECUTE FUNCTION reject_order_item_insert()
	`)
	if err != nil {
		t.Fatalf("create order item failure trigger: %v", err)
	}
	rollbackRequest, err := http.NewRequest(
		http.MethodPost,
		server.URL+"/api/customer/orders",
		bytes.NewBufferString(`{"product_id":10,"quantity":1}`),
	)
	if err != nil {
		t.Fatalf("create rollback order request: %v", err)
	}
	rollbackRequest.Header.Set("Content-Type", "application/json")
	rollbackRequest.Header.Set("Authorization", "Bearer "+token)
	rollbackResponse, err := server.Client().Do(rollbackRequest)
	if err != nil {
		t.Fatalf("submit rollback order: %v", err)
	}
	rollbackResponse.Body.Close()
	if rollbackResponse.StatusCode != http.StatusInternalServerError {
		t.Fatalf("rollback order status = %d, want 500", rollbackResponse.StatusCode)
	}

	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM orders").Scan(&orderCount); err != nil {
		t.Fatalf("count orders after failed checkout: %v", err)
	}
	if orderCount != 1 {
		t.Fatalf("failed checkout persisted an order; count = %d, want 1", orderCount)
	}
	if err := db.QueryRowContext(ctx, "SELECT stock FROM products WHERE id = 10").Scan(&remainingStock); err != nil {
		t.Fatalf("read stock after failed checkout: %v", err)
	}
	if remainingStock != 1 {
		t.Fatalf("failed checkout changed product stock to %d, want 1", remainingStock)
	}
}
