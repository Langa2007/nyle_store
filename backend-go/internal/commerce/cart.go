package commerce

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type cartItemInput struct {
	productID any
	quantity  any
}

func (s *Service) getCart(w http.ResponseWriter, r *http.Request) {
	cartID, err := s.getOrCreateCart(
		r.Context(),
		cartUserID(r.URL.Query().Get("user_id")),
		cartSessionID(r.URL.Query().Get("session_id")),
	)
	if err != nil {
		log.Printf("get cart: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get cart"})
		return
	}
	items, err := s.cartItems(r.Context(), cartID)
	if err != nil {
		log.Printf("get cart items: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to get cart"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cart_id": cartID, "items": items})
}

func (s *Service) addToCart(w http.ResponseWriter, r *http.Request) {
	values, ok := decodeCartBody(w, r)
	if !ok {
		return
	}
	productID, hasProductID := values["product_id"]
	if !hasProductID || !cartTruthy(productID) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "product_id required"})
		return
	}
	quantity, hasQuantity := values["quantity"]
	if !hasQuantity {
		quantity = int64(1)
	}
	cartID, err := s.getOrCreateCart(
		r.Context(),
		cartUserID(values["user_id"]),
		cartSessionID(values["session_id"]),
	)
	if err != nil {
		log.Printf("add to cart: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add to cart"})
		return
	}

	var itemID int64
	var currentQuantity int64
	err = s.db.QueryRowContext(r.Context(),
		"SELECT id, quantity FROM cart_items WHERE cart_id = $1 AND product_id = $2",
		cartID, cartDBValue(productID),
	).Scan(&itemID, &currentQuantity)
	switch {
	case err == nil:
		nextQuantity := cartAdd(currentQuantity, quantity)
		if _, err := s.db.ExecContext(r.Context(),
			"UPDATE cart_items SET quantity = $1 WHERE id = $2", nextQuantity, itemID,
		); err != nil {
			log.Printf("increment cart item: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add to cart"})
			return
		}
	case errors.Is(err, sql.ErrNoRows):
		if _, err := s.db.ExecContext(r.Context(),
			"INSERT INTO cart_items(cart_id, product_id, quantity) VALUES($1,$2,$3)",
			cartID, cartDBValue(productID), cartDBValue(quantity),
		); err != nil {
			log.Printf("insert cart item: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add to cart"})
			return
		}
	default:
		log.Printf("find cart item: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add to cart"})
		return
	}

	items, err := s.cartItems(r.Context(), cartID)
	if err == nil {
		_, err = s.db.ExecContext(r.Context(), "UPDATE cart SET updated_at = now() WHERE id = $1", cartID)
	}
	if err != nil {
		log.Printf("finish add to cart: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to add to cart"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cart_id": cartID, "items": items})
}

func (s *Service) updateCartItem(w http.ResponseWriter, r *http.Request) {
	values, ok := decodeCartBody(w, r)
	if !ok {
		return
	}
	quantity, present := values["quantity"]
	if present && cartNumber(quantity) < 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "quantity must be >= 1"})
		return
	}
	var value any
	if present {
		value = quantity
	}
	if _, err := s.db.ExecContext(r.Context(),
		"UPDATE cart_items SET quantity = $1 WHERE id = $2", cartDBValue(value), r.PathValue("id"),
	); err != nil {
		log.Printf("update cart item: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update cart item"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Service) removeCartItem(w http.ResponseWriter, r *http.Request) {
	if _, err := s.db.ExecContext(r.Context(), "DELETE FROM cart_items WHERE id = $1", r.PathValue("id")); err != nil {
		log.Printf("remove cart item: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to remove cart item"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Service) syncCart(w http.ResponseWriter, r *http.Request) {
	values, ok := decodeCartBody(w, r)
	if !ok {
		return
	}
	cartID, err := s.getOrCreateCart(
		r.Context(),
		cartUserID(values["user_id"]),
		cartSessionID(values["session_id"]),
	)
	if err != nil {
		log.Printf("sync cart: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
		return
	}
	if _, err := s.db.ExecContext(r.Context(), "DELETE FROM cart_items WHERE cart_id = $1", cartID); err != nil {
		log.Printf("clear cart for sync: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
		return
	}

	rawItems, present := values["items"]
	if !present {
		rawItems = []any{}
	}
	items, ok := rawItems.([]any)
	if !ok {
		log.Printf("sync cart: items must be an array")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
		return
	}
	for _, rawItem := range items {
		itemMap, ok := rawItem.(map[string]any)
		if !ok {
			log.Printf("sync cart: item must be an object")
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
			return
		}
		item := cartItemInput{productID: itemMap["product_id"], quantity: itemMap["quantity"]}
		if _, err := s.db.ExecContext(r.Context(),
			"INSERT INTO cart_items(cart_id, product_id, quantity) VALUES($1,$2,$3)",
			cartID, cartDBValue(item.productID), cartDBValue(item.quantity),
		); err != nil {
			log.Printf("insert synced cart item: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
			return
		}
	}
	if _, err := s.db.ExecContext(r.Context(), "UPDATE cart SET updated_at = now() WHERE id = $1", cartID); err != nil {
		log.Printf("update synced cart timestamp: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
		return
	}
	rows, err := s.cartItems(r.Context(), cartID)
	if err != nil {
		log.Printf("read synced cart: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync cart"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cart_id": cartID, "items": rows})
}

func (s *Service) getOrCreateCart(ctx context.Context, userID, sessionID string) (int64, error) {
	if userID != "" {
		var existingUser string
		err := s.db.QueryRowContext(ctx,
			"SELECT id::text FROM users WHERE id::text = $1 LIMIT 1", userID,
		).Scan(&existingUser)
		if err == nil {
			var cartID int64
			err = s.db.QueryRowContext(ctx,
				"SELECT id FROM cart WHERE user_id = $1 LIMIT 1", existingUser,
			).Scan(&cartID)
			if err == nil {
				return cartID, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return 0, err
			}
			return s.insertCart(ctx, "INSERT INTO cart(user_id) VALUES($1) RETURNING id", existingUser)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		log.Printf("[cart] ignoring unknown user_id %q and falling back to session cart", userID)
	}

	if sessionID == "" {
		randomID := make([]byte, 12)
		if _, err := rand.Read(randomID); err != nil {
			return 0, fmt.Errorf("generate anonymous cart session: %w", err)
		}
		sessionID = fmt.Sprintf("s_%d_%s", time.Now().UnixMilli(), hex.EncodeToString(randomID))
	}
	var cartID int64
	err := s.db.QueryRowContext(ctx,
		"SELECT id FROM cart WHERE session_id = $1 LIMIT 1", sessionID,
	).Scan(&cartID)
	if err == nil {
		return cartID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return s.insertCart(ctx, "INSERT INTO cart(session_id) VALUES($1) RETURNING id", sessionID)
}

func (s *Service) insertCart(ctx context.Context, query, ownerID string) (int64, error) {
	var cartID int64
	err := s.db.QueryRowContext(ctx, query, ownerID).Scan(&cartID)
	return cartID, err
}

func (s *Service) cartItems(ctx context.Context, cartID int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ci.id, ci.product_id, ci.quantity, p.name, p.price, p.image_url
		FROM cart_items ci
		LEFT JOIN products p ON p.id = ci.product_id
		WHERE ci.cart_id = $1
	`, cartID)
	if err != nil {
		return nil, err
	}
	return scanRows(rows)
}

func decodeCartBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	values := make(map[string]any)
	if err := decoder.Decode(&values); err != nil {
		if errors.Is(err, io.EOF) {
			return values, true
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return nil, false
	}
	return values, true
}

func cartUserID(value any) string {
	if !cartTruthy(value) {
		return ""
	}
	return strings.TrimSpace(cartString(value))
}

func cartSessionID(value any) string {
	if !cartTruthy(value) {
		return ""
	}
	return cartString(value)
}

func cartString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "true"
		}
	}
	return ""
}

func cartTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case json.Number:
		number, err := typed.Float64()
		return err == nil && number != 0
	case float64:
		return typed != 0
	default:
		return true
	}
}

func cartNumber(value any) float64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case bool:
		if typed {
			return 1
		}
		return 0
	case json.Number:
		number, _ := typed.Float64()
		return number
	case float64:
		return typed
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0
		}
		number, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return math.NaN()
		}
		return number
	default:
		return math.NaN()
	}
}

func cartAdd(current int64, next any) any {
	if text, ok := next.(string); ok {
		return strconv.FormatInt(current, 10) + text
	}
	sum := cartNumber(current) + cartNumber(next)
	if sum == math.Trunc(sum) && sum >= math.MinInt64 && sum <= math.MaxInt64 {
		return int64(sum)
	}
	return sum
}

func cartDBValue(value any) any {
	number, ok := value.(json.Number)
	if !ok {
		return value
	}
	if integer, err := number.Int64(); err == nil {
		return integer
	}
	if decimal, err := number.Float64(); err == nil {
		return decimal
	}
	return number.String()
}
