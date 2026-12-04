package commerce_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func TestCartPostgresPersistenceReadBackAndSync(t *testing.T) {
	databaseURL, ok := os.LookupEnv("NYLE_TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("NYLE_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := platform.OpenDatabase(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to isolated cart test database: %v", err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	schema := fmt.Sprintf("cart_it_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create isolated cart schema: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	}()
	if _, err := db.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
		t.Fatalf("select isolated cart schema: %v", err)
	}
	statements := []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY)`,
		`CREATE TABLE products (
			id SERIAL PRIMARY KEY,
			name TEXT NOT NULL,
			price NUMERIC(10,2) NOT NULL,
			image_url TEXT
		)`,
		`CREATE TABLE cart (
			id SERIAL PRIMARY KEY,
			user_id TEXT,
			session_id VARCHAR(255),
			updated_at TIMESTAMPTZ DEFAULT now()
		)`,
		`CREATE TABLE cart_items (
			id SERIAL PRIMARY KEY,
			cart_id INTEGER NOT NULL REFERENCES cart(id) ON DELETE CASCADE,
			product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
			quantity INTEGER NOT NULL DEFAULT 1,
			UNIQUE (cart_id, product_id)
		)`,
		`INSERT INTO users (id) VALUES ('customer-1')`,
		`INSERT INTO products (id, name, price, image_url)
		VALUES (10, 'Desk lamp', 25.50, 'lamp.png'), (11, 'Notebook', 4.25, 'notebook.png')`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("initialize isolated cart test schema: %v", err)
		}
	}

	service, err := commerce.NewService(db)
	if err != nil {
		t.Fatalf("create cart service: %v", err)
	}
	server := httptest.NewServer(platform.NewHandler(config.Config{}, service))
	defer server.Close()

	first := cartRequest(t, server.Client(), http.MethodPost, server.URL+"/api/cart/items",
		`{"user_id":"customer-1","product_id":10,"quantity":2}`)
	assertCartStatus(t, first, http.StatusOK)
	cartID := readCartID(t, first)
	var storedQuantity int
	if err := db.QueryRowContext(ctx,
		"SELECT quantity FROM cart_items WHERE cart_id = $1 AND product_id = 10", cartID,
	).Scan(&storedQuantity); err != nil || storedQuantity != 2 {
		t.Fatalf("persisted quantity = %d, error = %v; want 2", storedQuantity, err)
	}

	readback, err := server.Client().Get(server.URL + "/api/cart?user_id=customer-1")
	if err != nil {
		t.Fatalf("GET cart read-back: %v", err)
	}
	assertCartStatus(t, readback, http.StatusOK)
	if got := readCartItemCount(t, readback); got != 1 {
		t.Fatalf("read-back item count = %d, want 1", got)
	}

	synced := cartRequest(t, server.Client(), http.MethodPost, server.URL+"/api/cart/sync",
		`{"user_id":"customer-1","items":[{"product_id":11,"quantity":3}]}`)
	assertCartStatus(t, synced, http.StatusOK)
	synced.Body.Close()
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM cart_items WHERE cart_id = $1 AND product_id = 10", cartID,
	).Scan(&storedQuantity); err != nil || storedQuantity != 0 {
		t.Fatalf("old item count = %d, error = %v; want 0 after sync", storedQuantity, err)
	}
	var itemID int64
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM cart_items WHERE cart_id = $1 AND product_id = 11", cartID,
	).Scan(&itemID); err != nil {
		t.Fatalf("read synced item id: %v", err)
	}

	updated := cartRequest(t, server.Client(), http.MethodPut, server.URL+"/api/cart/items/"+strconv.FormatInt(itemID, 10),
		`{"quantity":4}`)
	assertCartStatus(t, updated, http.StatusOK)
	updated.Body.Close()
	if err := db.QueryRowContext(ctx, "SELECT quantity FROM cart_items WHERE id = $1", itemID).
		Scan(&storedQuantity); err != nil || storedQuantity != 4 {
		t.Fatalf("updated quantity = %d, error = %v; want 4", storedQuantity, err)
	}

	request, err := http.NewRequest(http.MethodDelete,
		server.URL+"/api/cart/items/"+strconv.FormatInt(itemID, 10), nil)
	if err != nil {
		t.Fatalf("create cart delete request: %v", err)
	}
	deleted, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("DELETE cart item: %v", err)
	}
	assertCartStatus(t, deleted, http.StatusOK)
	deleted.Body.Close()
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM cart_items WHERE id = $1", itemID).
		Scan(&storedQuantity); err != nil || storedQuantity != 0 {
		t.Fatalf("deleted item count = %d, error = %v; want 0", storedQuantity, err)
	}
}

func cartRequest(t *testing.T, client *http.Client, method, url, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(method, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("create cart request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("POST cart request: %v", err)
	}
	return response
}

func assertCartStatus(t *testing.T, response *http.Response, want int) {
	t.Helper()
	if response.StatusCode != want {
		t.Fatalf("status = %d, want %d", response.StatusCode, want)
	}
}

func readCartID(t *testing.T, response *http.Response) int64 {
	t.Helper()
	defer response.Body.Close()
	var body struct {
		CartID int64 `json:"cart_id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode cart response: %v", err)
	}
	if body.CartID < 1 {
		t.Fatalf("cart_id = %d, want positive ID", body.CartID)
	}
	return body.CartID
}

func readCartItemCount(t *testing.T, response *http.Response) int {
	t.Helper()
	defer response.Body.Close()
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode cart read-back: %v", err)
	}
	return len(body.Items)
}
