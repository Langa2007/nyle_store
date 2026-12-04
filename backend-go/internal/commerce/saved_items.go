package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
)

const maxRecentlyViewedItems = 24

type Service struct {
	db                  *sql.DB
	cartMutationLimiter Middleware
	searchLimiter       Middleware
}

type ServiceLimiters struct {
	CartMutation Middleware
	Search       Middleware
}

func NewService(db *sql.DB, cartMutationLimiter ...Middleware) (*Service, error) {
	limiters := ServiceLimiters{}
	if len(cartMutationLimiter) > 0 {
		limiters.CartMutation = cartMutationLimiter[0]
	}
	return NewServiceWithLimiters(db, limiters)
}

func NewServiceWithLimiters(db *sql.DB, limiters ServiceLimiters) (*Service, error) {
	if db == nil {
		return nil, errors.New("commerce database is required")
	}
	return &Service{
		db:                  db,
		cartMutationLimiter: limiters.CartMutation,
		searchLimiter:       limiters.Search,
	}, nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cart", s.getCart)
	mux.HandleFunc("GET /api/cart/{$}", s.getCart)
	mux.Handle("POST /api/cart/items", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.addToCart)))
	mux.Handle("POST /api/cart/items/{$}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.addToCart)))
	mux.Handle("PUT /api/cart/items/{id}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.updateCartItem)))
	mux.Handle("PUT /api/cart/items/{id}/{$}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.updateCartItem)))
	mux.Handle("DELETE /api/cart/items/{id}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.removeCartItem)))
	mux.Handle("DELETE /api/cart/items/{id}/{$}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.removeCartItem)))
	mux.Handle("POST /api/cart/sync", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.syncCart)))
	mux.Handle("POST /api/cart/sync/{$}", applyMiddleware(s.cartMutationLimiter, http.HandlerFunc(s.syncCart)))

	mux.Handle("GET /api/products/search", applyMiddleware(s.searchLimiter, http.HandlerFunc(s.searchAndFilterProducts)))
	mux.Handle("GET /api/products/search/{$}", applyMiddleware(s.searchLimiter, http.HandlerFunc(s.searchAndFilterProducts)))
	mux.Handle("GET /api/products/categories", http.HandlerFunc(s.listProductCategories))
	mux.Handle("GET /api/products/categories/{$}", http.HandlerFunc(s.listProductCategories))
	mux.Handle("GET /api/products", applyMiddleware(s.searchLimiter, http.HandlerFunc(s.listProducts)))
	mux.Handle("GET /api/products/{$}", applyMiddleware(s.searchLimiter, http.HandlerFunc(s.listProducts)))
	mux.HandleFunc("GET /api/products/{id}", s.getProductByID)
	mux.HandleFunc("GET /api/products/{id}/{$}", s.getProductByID)

	mux.HandleFunc("GET /api/wishlist", s.getWishlist)
	mux.HandleFunc("POST /api/wishlist/toggle", s.toggleWishlistItem)
	mux.HandleFunc("POST /api/wishlist/sync", s.syncWishlist)
	mux.HandleFunc("DELETE /api/wishlist/items/{productId}", s.removeWishlistItem)

	mux.HandleFunc("GET /api/recently-viewed", s.getRecentlyViewed)
	mux.HandleFunc("POST /api/recently-viewed", s.trackRecentlyViewed)
	mux.HandleFunc("POST /api/recently-viewed/sync", s.syncRecentlyViewed)
	mux.HandleFunc("DELETE /api/recently-viewed", s.clearRecentlyViewed)
}

type actor struct {
	userID    string
	sessionID string
}

func (a actor) value() string {
	if a.userID != "" {
		return a.userID
	}
	return a.sessionID
}

func (a actor) column(alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if a.userID != "" {
		return prefix + "user_id::text = $1"
	}
	return prefix + "session_id = $1"
}

type requestValues map[string]any

func requestData(r *http.Request) (requestValues, error) {
	values := requestValues{}
	if r.Body == nil {
		return values, nil
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := decoder.Decode(&values); err != nil {
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		return nil, err
	}
	return values, nil
}

func (v requestValues) nullish(name string, fallback any) any {
	value, ok := v[name]
	if !ok || value == nil {
		return fallback
	}
	return value
}

func normalizedID(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return strings.TrimSpace(typed.String())
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func actorForRequest(w http.ResponseWriter, r *http.Request) (actor, requestValues, bool) {
	values, err := requestData(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return actor{}, nil, false
	}
	userID := normalizedID(values.nullish("user_id", r.URL.Query().Get("user_id")))
	sessionID := normalizedID(values.nullish("session_id", r.URL.Query().Get("session_id")))
	if userID == "" && sessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id or session_id is required"})
		return actor{}, nil, false
	}
	if userID != "" {
		sessionID = ""
	}
	return actor{userID: userID, sessionID: sessionID}, values, true
}

func productID(value any) (int64, bool) {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case bool:
		if typed {
			number = 1
		}
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		number = parsed
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false
		}
		number = parsed
	default:
		return 0, false
	}
	if number <= 0 || number != float64(int64(number)) {
		return 0, false
	}
	return int64(number), true
}

func requestProductID(values requestValues) (int64, bool) {
	return productID(values["product_id"])
}

func (s *Service) getWishlist(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	items, err := s.wishlistItems(r.Context(), actor)
	if err != nil {
		log.Printf("get wishlist: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch wishlist"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Service) toggleWishlistItem(w http.ResponseWriter, r *http.Request) {
	actor, values, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	id, valid := requestProductID(values)
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid product_id is required"})
		return
	}
	ctx := r.Context()
	var existingID int64
	err := s.db.QueryRowContext(ctx,
		"SELECT id FROM wishlist_items WHERE "+actor.column("")+" AND product_id = $2 LIMIT 1",
		actor.value(), id,
	).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("toggle wishlist lookup: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update wishlist"})
		return
	}

	wishlisted := errors.Is(err, sql.ErrNoRows)
	if wishlisted {
		query := `INSERT INTO wishlist_items (user_id, product_id, created_at, updated_at)
			VALUES ((SELECT id FROM users WHERE id::text = $1), $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
		if actor.userID == "" {
			query = `INSERT INTO wishlist_items (session_id, product_id, created_at, updated_at)
				VALUES ($1, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
		}
		if _, err := s.db.ExecContext(ctx, query, actor.value(), id); err != nil {
			log.Printf("toggle wishlist insert: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update wishlist"})
			return
		}
	} else {
		query := "DELETE FROM wishlist_items WHERE user_id::text = $1 AND product_id = $2"
		if actor.userID == "" {
			query = "DELETE FROM wishlist_items WHERE session_id = $1 AND product_id = $2"
		}
		if _, err := s.db.ExecContext(ctx, query, actor.value(), id); err != nil {
			log.Printf("toggle wishlist delete: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update wishlist"})
			return
		}
	}
	count, err := s.wishlistCount(ctx, actor)
	if err != nil {
		log.Printf("toggle wishlist count: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update wishlist"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "wishlisted": wishlisted, "count": count})
}

func (s *Service) removeWishlistItem(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("productId"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid productId is required"})
		return
	}
	query := "DELETE FROM wishlist_items WHERE user_id::text = $1 AND product_id = $2"
	if actor.userID == "" {
		query = "DELETE FROM wishlist_items WHERE session_id = $1 AND product_id = $2"
	}
	if _, err := s.db.ExecContext(r.Context(), query, actor.value(), id); err != nil {
		log.Printf("remove wishlist item: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to remove wishlist item"})
		return
	}
	count, err := s.wishlistCount(r.Context(), actor)
	if err != nil {
		log.Printf("remove wishlist count: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to remove wishlist item"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "count": count})
}

func (s *Service) syncWishlist(w http.ResponseWriter, r *http.Request) {
	values, err := requestData(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	userID := normalizedID(values["user_id"])
	sessionID := normalizedID(values["session_id"])
	if userID == "" || sessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id and session_id are required"})
		return
	}
	ctx := r.Context()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO wishlist_items (user_id, product_id, created_at, updated_at)
		SELECT (SELECT id FROM users WHERE id::text = $1), w.product_id, w.created_at, CURRENT_TIMESTAMP
		FROM wishlist_items w
		WHERE w.session_id = $2
		ON CONFLICT (user_id, product_id)
		DO UPDATE SET updated_at = CURRENT_TIMESTAMP
	`, userID, sessionID)
	if err == nil {
		_, err = s.db.ExecContext(ctx, "DELETE FROM wishlist_items WHERE session_id = $1", sessionID)
	}
	if err != nil {
		log.Printf("sync wishlist: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync wishlist"})
		return
	}
	actor := actor{userID: userID}
	items, err := s.wishlistItems(ctx, actor)
	if err != nil {
		log.Printf("sync wishlist fetch: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync wishlist"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "items": items, "count": len(items)})
}

func (s *Service) wishlistItems(ctx context.Context, actor actor) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT w.id AS wishlist_id, w.product_id, w.created_at AS wished_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM wishlist_items w
		INNER JOIN products p ON p.id = w.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE `+actor.column("w")+` AND p.status = 'approved'
		ORDER BY w.created_at DESC
	`, actor.value())
	if err != nil {
		return nil, err
	}
	return scanRows(rows)
}

func (s *Service) wishlistCount(ctx context.Context, actor actor) (int, error) {
	return s.itemCount(ctx, "wishlist_items", actor)
}

func (s *Service) getRecentlyViewed(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	limit := 8
	if parsed, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && parsed != 0 {
		limit = parsed
	}
	items, err := s.recentlyViewedItems(r.Context(), actor, limit)
	if err != nil {
		log.Printf("get recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch recently viewed items"})
		return
	}
	count, err := s.recentlyViewedCount(r.Context(), actor)
	if err != nil {
		log.Printf("get recently viewed count: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch recently viewed items"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": count})
}

func (s *Service) trackRecentlyViewed(w http.ResponseWriter, r *http.Request) {
	actor, values, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	id, valid := requestProductID(values)
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Valid product_id is required"})
		return
	}
	query := `
		INSERT INTO recently_viewed_items (user_id, product_id, viewed_at, created_at, updated_at)
		VALUES ((SELECT id FROM users WHERE id::text = $1), $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, product_id)
		DO UPDATE SET viewed_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
	`
	if actor.userID == "" {
		query = `
			INSERT INTO recently_viewed_items (session_id, product_id, viewed_at, created_at, updated_at)
			VALUES ($1, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			ON CONFLICT (session_id, product_id)
			DO UPDATE SET viewed_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		`
	}
	if _, err := s.db.ExecContext(r.Context(), query, actor.value(), id); err != nil {
		log.Printf("track recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to track recently viewed item"})
		return
	}
	if err := s.trimRecentlyViewed(r.Context(), actor); err != nil {
		log.Printf("trim recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to track recently viewed item"})
		return
	}
	count, err := s.recentlyViewedCount(r.Context(), actor)
	if err != nil {
		log.Printf("count recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to track recently viewed item"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "count": count})
}

func (s *Service) clearRecentlyViewed(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := actorForRequest(w, r)
	if !ok {
		return
	}
	query := "DELETE FROM recently_viewed_items WHERE user_id::text = $1"
	if actor.userID == "" {
		query = "DELETE FROM recently_viewed_items WHERE session_id = $1"
	}
	if _, err := s.db.ExecContext(r.Context(), query, actor.value()); err != nil {
		log.Printf("clear recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to clear recently viewed items"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "count": 0, "items": []any{}})
}

func (s *Service) syncRecentlyViewed(w http.ResponseWriter, r *http.Request) {
	values, err := requestData(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	userID := normalizedID(values["user_id"])
	sessionID := normalizedID(values["session_id"])
	if userID == "" || sessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id and session_id are required"})
		return
	}
	ctx := r.Context()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO recently_viewed_items (user_id, product_id, viewed_at, created_at, updated_at)
		SELECT (SELECT id FROM users WHERE id::text = $1), rv.product_id, rv.viewed_at, rv.created_at, CURRENT_TIMESTAMP
		FROM recently_viewed_items rv
		WHERE rv.session_id = $2
		ON CONFLICT (user_id, product_id)
		DO UPDATE SET viewed_at = EXCLUDED.viewed_at, updated_at = CURRENT_TIMESTAMP
	`, userID, sessionID)
	if err == nil {
		_, err = s.db.ExecContext(ctx, "DELETE FROM recently_viewed_items WHERE session_id = $1", sessionID)
	}
	actor := actor{userID: userID}
	if err == nil {
		err = s.trimRecentlyViewed(ctx, actor)
	}
	if err != nil {
		log.Printf("sync recently viewed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync recently viewed items"})
		return
	}
	items, err := s.recentlyViewedItems(ctx, actor, 8)
	if err != nil {
		log.Printf("sync recently viewed fetch: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync recently viewed items"})
		return
	}
	count, err := s.recentlyViewedCount(ctx, actor)
	if err != nil {
		log.Printf("sync recently viewed count: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to sync recently viewed items"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "items": items, "count": count})
}

func (s *Service) recentlyViewedItems(ctx context.Context, actor actor, limit int) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT rv.id AS recently_viewed_id, rv.product_id, rv.viewed_at,
			p.*, COALESCE(v.legal_name, v.company_name, 'Unknown Seller') AS vendor_name
		FROM recently_viewed_items rv
		INNER JOIN products p ON p.id = rv.product_id
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE `+actor.column("rv")+` AND p.status = 'approved'
		ORDER BY rv.viewed_at DESC
		LIMIT $2
	`, actor.value(), limit)
	if err != nil {
		return nil, err
	}
	return scanRows(rows)
}

func (s *Service) recentlyViewedCount(ctx context.Context, actor actor) (int, error) {
	return s.itemCount(ctx, "recently_viewed_items", actor)
}

func (s *Service) itemCount(ctx context.Context, table string, actor actor) (int, error) {
	if table != "wishlist_items" && table != "recently_viewed_items" {
		return 0, fmt.Errorf("unsupported saved-items table %q", table)
	}
	query := "SELECT COUNT(*)::int AS count FROM " + table + " AS i WHERE " + actor.column("i")
	var count int
	err := s.db.QueryRowContext(ctx, query, actor.value()).Scan(&count)
	return count, err
}

func (s *Service) trimRecentlyViewed(ctx context.Context, actor actor) error {
	query := `
		DELETE FROM recently_viewed_items
		WHERE id IN (
			SELECT id FROM recently_viewed_items
			WHERE user_id::text = $1
			ORDER BY viewed_at DESC
			OFFSET $2
		)
	`
	if actor.userID == "" {
		query = `
			DELETE FROM recently_viewed_items
			WHERE id IN (
				SELECT id FROM recently_viewed_items
				WHERE session_id = $1
				ORDER BY viewed_at DESC
				OFFSET $2
			)
		`
	}
	_, err := s.db.ExecContext(ctx, query, actor.value(), maxRecentlyViewedItems)
	return err
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		item := make(map[string]any, len(columns))
		for i, column := range columns {
			if bytes, ok := values[i].([]byte); ok {
				item[column] = string(bytes)
			} else {
				item[column] = values[i]
			}
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
