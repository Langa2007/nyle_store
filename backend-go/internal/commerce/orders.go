package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
)

type Middleware func(http.Handler) http.Handler

type OrderService struct {
	db           *sql.DB
	userAuth     Middleware
	adminAuth    Middleware
	orderLimiter Middleware
}

type orderItemInput struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

type orderCreateInput struct {
	UserID             any              `json:"user_id"`
	Items              []orderItemInput `json:"items"`
	ShippingLocationID any              `json:"shipping_location_id"`
	ShippingAddress    any              `json:"shipping_address"`
}

type orderExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func NewOrderService(db *sql.DB, userAuth, adminAuth, orderLimiter Middleware) (*OrderService, error) {
	if db == nil {
		return nil, fmt.Errorf("orders database is required")
	}
	return &OrderService{
		db:           db,
		userAuth:     userAuth,
		adminAuth:    adminAuth,
		orderLimiter: orderLimiter,
	}, nil
}

func (s *OrderService) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/orders", applyMiddleware(s.orderLimiter, http.HandlerFunc(s.createAdminOrder)))
	mux.HandleFunc("GET /api/orders", s.listAllOrders)
	mux.Handle("GET /api/orders/details", applyMiddleware(s.adminAuth, http.HandlerFunc(s.listDetailedOrders)))
	mux.HandleFunc("GET /api/orders/user/{id}", s.listOrdersByUser)
	mux.Handle("PUT /api/orders/{id}/status", applyMiddleware(s.adminAuth, http.HandlerFunc(s.updateOrderStatus)))

	customerCreate := applyMiddleware(s.orderLimiter, http.HandlerFunc(s.createCustomerOrder))
	customerCreate = applyMiddleware(s.userAuth, customerCreate)
	mux.Handle("POST /api/customer/orders", customerCreate)
	mux.HandleFunc("GET /api/customer/orders", s.listCustomerOrders)
	customerOrderDetail := applyMiddleware(s.userAuth, http.HandlerFunc(s.getCustomerOrder))
	mux.Handle("GET /api/customer/orders/{id}", customerOrderDetail)
	mux.Handle("GET /api/orders/{id}", customerOrderDetail)
}

func applyMiddleware(middleware Middleware, next http.Handler) http.Handler {
	if middleware == nil {
		return next
	}
	return middleware(next)
}

func (s *OrderService) createAdminOrder(w http.ResponseWriter, r *http.Request) {
	var request orderCreateInput
	if !decodeOrderJSON(w, r, &request) {
		return
	}
	if request.UserID == nil || len(request.Items) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid input. Please include user_id and at least one item.",
		})
		return
	}
	s.createOrderResponse(
		w,
		r,
		normalizeOrderValue(request.UserID),
		request.Items,
		normalizeOrderValue(request.ShippingLocationID),
		request.ShippingAddress,
		false,
	)
}

func (s *OrderService) createCustomerOrder(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ProductID          int64 `json:"product_id"`
		Quantity           int64 `json:"quantity"`
		ShippingAddress    any   `json:"shipping_address"`
		ShippingLocationID any   `json:"shipping_location_id"`
	}
	if !decodeOrderJSON(w, r, &request) {
		return
	}
	if request.ProductID == 0 || request.Quantity == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Missing required fields: product_id and quantity",
		})
		return
	}
	claims, ok := auth.ClaimsFromRequest(r)
	if !ok || claims["id"] == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Access denied. No token provided."})
		return
	}
	items := []orderItemInput{{ProductID: request.ProductID, Quantity: request.Quantity}}
	s.createOrderResponse(
		w,
		r,
		normalizeOrderValue(claims["id"]),
		items,
		normalizeOrderValue(request.ShippingLocationID),
		request.ShippingAddress,
		true,
	)
}

func (s *OrderService) createOrderResponse(
	w http.ResponseWriter,
	r *http.Request,
	userID any,
	items []orderItemInput,
	shippingLocationID any,
	shippingAddress any,
	customerContract bool,
) {
	orderID, total, err := createOrder(r.Context(), s.db, userID, items, shippingLocationID, shippingAddress)
	if err != nil {
		if customerContract {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		} else {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error":   "Failed to create order",
				"details": err.Error(),
			})
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":  "Order placed successfully",
		"order_id": orderID,
		"total":    total,
	})
}

func createOrder(
	ctx context.Context,
	db *sql.DB,
	userID any,
	items []orderItemInput,
	shippingLocationID any,
	shippingAddress any,
) (int64, float64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var total float64
	for _, item := range items {
		if item.ProductID <= 0 || item.Quantity <= 0 {
			return 0, 0, fmt.Errorf("Product ID and quantity must be positive")
		}
		var price float64
		var stock int64
		err := tx.QueryRowContext(ctx,
			"SELECT price, stock FROM products WHERE id = $1 FOR UPDATE",
			item.ProductID,
		).Scan(&price, &stock)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, fmt.Errorf("Product ID %d not found", item.ProductID)
		}
		if err != nil {
			return 0, 0, err
		}
		if stock < item.Quantity {
			return 0, 0, fmt.Errorf("Insufficient stock for Product ID %d", item.ProductID)
		}
		total += price * float64(item.Quantity)
	}

	var orderID int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO orders (user_id, total_amount, shipping_location_id, shipping_address)
		 VALUES ($1, $2, $3, $4) RETURNING id`,
		userID, total, shippingLocationID, shippingAddress,
	).Scan(&orderID)
	if err != nil {
		return 0, 0, err
	}

	for _, item := range items {
		var price float64
		var vendorID sql.NullInt64
		if err := tx.QueryRowContext(ctx,
			"SELECT price, vendor_id FROM products WHERE id = $1",
			item.ProductID,
		).Scan(&price, &vendorID); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO order_items (order_id, product_id, vendor_id, quantity, price)
			 VALUES ($1, $2, $3, $4, $5)`,
			orderID, item.ProductID, nullableID(vendorID), item.Quantity, price,
		); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE products SET stock = stock - $1 WHERE id = $2",
			item.Quantity, item.ProductID,
		); err != nil {
			return 0, 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	committed = true
	return orderID, total, nil
}

func nullableID(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func normalizeOrderValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		return typed.String()
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed)
		}
		return typed
	default:
		return value
	}
}

func (s *OrderService) listAllOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := s.ordersWithItems(r.Context(), "SELECT * FROM orders ORDER BY created_at DESC")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch orders"})
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *OrderService) listOrdersByUser(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("id")
	orders, err := s.ordersWithItems(r.Context(),
		"SELECT * FROM orders WHERE user_id = $1 ORDER BY created_at DESC", userID,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch user orders"})
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *OrderService) listDetailedOrders(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT
			o.id AS order_id,
			o.created_at,
			o.total_amount,
			u.id AS user_id,
			u.name AS user_name,
			u.email AS user_email,
			json_agg(json_build_object(
				'product_id', p.id,
				'product_name', p.name,
				'price', oi.price,
				'quantity', oi.quantity
			)) AS items
		FROM orders o
		JOIN users u ON o.user_id = u.id
		JOIN order_items oi ON o.id = oi.order_id
		JOIN products p ON oi.product_id = p.id
		GROUP BY o.id, u.id
		ORDER BY o.created_at DESC
	`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch orders with details"})
		return
	}
	result, err := collectRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch orders with details"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *OrderService) updateOrderStatus(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Status any `json:"status"`
	}
	if !decodeOrderJSON(w, r, &request) {
		return
	}
	_, err := s.db.ExecContext(r.Context(),
		"UPDATE orders SET status = $1 WHERE id = $2",
		request.Status, r.PathValue("id"),
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update order status"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Order status updated"})
}

func (s *OrderService) listCustomerOrders(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id required"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(),
		"SELECT id, total_amount AS total, status, created_at FROM orders WHERE user_id = $1 ORDER BY created_at DESC",
		userID,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to list orders"})
		return
	}
	result, err := collectRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to list orders"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *OrderService) getCustomerOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication required"})
		return
	}
	orderID := r.PathValue("id")
	order, err := queryOne(r.Context(), s.db, "SELECT * FROM orders WHERE id = $1", orderID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get order"})
		return
	}
	if fmt.Sprint(order["user_id"]) != fmt.Sprint(userID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT oi.*, p.name, p.image
		 FROM order_items oi
		 LEFT JOIN products p ON p.id = oi.product_id
		 WHERE oi.order_id = $1`,
		orderID,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get order"})
		return
	}
	items, err := collectRows(rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get order"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order, "items": items})
}

func (s *OrderService) ordersWithItems(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	orders, err := collectRows(rows)
	if err != nil {
		return nil, err
	}
	for _, order := range orders {
		items, err := queryRows(ctx, s.db,
			"SELECT product_id, quantity, price FROM order_items WHERE order_id = $1",
			order["id"],
		)
		if err != nil {
			return nil, err
		}
		order["items"] = items
	}
	return orders, nil
}

func queryOne(ctx context.Context, executor orderExecutor, query string, args ...any) (map[string]any, error) {
	rows, err := executor.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	records, err := collectRows(rows)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, sql.ErrNoRows
	}
	return records[0], nil
}

func queryRows(ctx context.Context, executor orderExecutor, query string, args ...any) ([]map[string]any, error) {
	rows, err := executor.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows)
}

func collectRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		record := make(map[string]any, len(columns))
		for i, column := range columns {
			value, ok := values[i].([]byte)
			if ok {
				record[column] = string(value)
			} else {
				record[column] = values[i]
			}
		}
		results = append(results, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func decodeOrderJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	if err := decoder.Decode(destination); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
