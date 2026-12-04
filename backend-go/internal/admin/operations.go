package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
)

type OperationLimiters struct {
	Search     Middleware
	AdminWrite Middleware
}

// OperationsService implements the mounted administrator vendor, user, order,
// category, and hero-slide routes. Media uploads are handled separately by the
// integrations layer; URL-based media fields remain supported here.
type OperationsService struct {
	db        *sql.DB
	authorize Middleware
	limiters  OperationLimiters
	media     integrations.MediaUploader
}

func NewOperationsService(db *sql.DB, authorize Middleware, limiters OperationLimiters, mediaUploaders ...integrations.MediaUploader) (*OperationsService, error) {
	if db == nil {
		return nil, errors.New("admin operations database is required")
	}
	if authorize == nil {
		return nil, errors.New("admin operations authorization is required")
	}
	var media integrations.MediaUploader
	if len(mediaUploaders) > 0 {
		media = mediaUploaders[0]
	}
	return &OperationsService{db: db, authorize: authorize, limiters: limiters, media: media}, nil
}

func (s *OperationsService) RegisterRoutes(mux *http.ServeMux) {
	register := func(method, path string, handler http.HandlerFunc, protected, write, search bool) {
		var next http.Handler = handler
		if search {
			if s.limiters.Search != nil {
				next = s.limiters.Search(next)
			}
		}
		if write {
			if s.limiters.AdminWrite != nil {
				next = s.limiters.AdminWrite(next)
			}
		}
		if protected {
			next = s.authorize(next)
		}
		mux.Handle(method+" "+path, next)
	}

	// Both Express routers expose this same list operation at the mount root.
	register(http.MethodGet, "/api/admin/vendors", s.listVendors, true, false, true)
	register(http.MethodGet, "/api/admin/vendors/{$}", s.listVendors, true, false, true)
	register(http.MethodGet, "/api/admin/vendors/pending", s.listPendingVendors, true, false, true)
	register(http.MethodPatch, "/api/admin/vendors/{id}/approve", s.approveVendor, true, true, false)
	register(http.MethodPatch, "/api/admin/vendors/{id}/reject", s.rejectVendor, true, true, false)
	register(http.MethodDelete, "/api/admin/vendors/{id}", s.deleteVendor, true, true, false)
	register(http.MethodPut, "/api/admin/vendors/{id}/approve", s.approveVendor, true, true, false)
	register(http.MethodPut, "/api/admin/vendors/{id}/reject", s.rejectVendor, true, true, false)

	register(http.MethodGet, "/api/admin/users/summary", s.userSummary, true, false, false)
	register(http.MethodGet, "/api/admin/users/search", s.searchUsers, true, false, true)
	register(http.MethodGet, "/api/admin/users", s.listUsers, true, false, false)
	register(http.MethodGet, "/api/admin/users/{id}", s.getUserByID, true, false, false)
	register(http.MethodDelete, "/api/admin/users/{id}", s.deleteUser, true, true, false)
	register(http.MethodPut, "/api/admin/users/{id}/promote", s.promoteUser, true, true, false)

	register(http.MethodPost, "/api/admin/categories", s.createCategory, true, true, false)
	// The Express category-list handler is intentionally public.
	register(http.MethodGet, "/api/admin/categories", s.listCategories, false, false, false)
	register(http.MethodPut, "/api/admin/categories/{id}", s.updateCategory, true, true, false)
	register(http.MethodDelete, "/api/admin/categories/{id}", s.deleteCategory, true, true, false)

	register(http.MethodGet, "/api/admin/orders", s.listOrders, true, false, false)
	register(http.MethodPut, "/api/admin/orders/{id}/status", s.updateOrderStatus, true, true, false)

	register(http.MethodPost, "/api/admin/hero-slides", s.createHeroSlide, true, true, false)
	register(http.MethodGet, "/api/admin/hero-slides", s.listHeroSlides, true, false, false)
	register(http.MethodPut, "/api/admin/hero-slides/{id}", s.updateHeroSlide, true, true, false)
	register(http.MethodDelete, "/api/admin/hero-slides/{id}", s.deleteHeroSlide, true, true, false)
}

func (s *OperationsService) listVendors(w http.ResponseWriter, r *http.Request) {
	s.queryRows(w, r,
		"SELECT id, legal_name, company_name, email, status, is_verified, created_at FROM vendors ORDER BY created_at DESC",
		http.StatusInternalServerError, map[string]string{"message": "Server error fetching vendors"},
	)
}

func (s *OperationsService) listPendingVendors(w http.ResponseWriter, r *http.Request) {
	s.queryRows(w, r,
		"SELECT id, legal_name, company_name, email, status, is_verified, created_at FROM vendors WHERE status = 'pending' ORDER BY created_at DESC",
		http.StatusInternalServerError, map[string]string{"message": "Server error fetching pending vendors"},
	)
}

func (s *OperationsService) queryRows(w http.ResponseWriter, r *http.Request, query string, status int, failure any) {
	rows, err := s.db.QueryContext(r.Context(), query)
	if err != nil {
		log.Printf("admin query failed: %v", err)
		writeJSON(w, status, failure)
		return
	}
	result, err := collectManagementRows(rows)
	if err != nil {
		log.Printf("admin scan failed: %v", err)
		writeJSON(w, status, failure)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *OperationsService) setVendorStatus(w http.ResponseWriter, r *http.Request, state, success, failure string) {
	_, err := s.db.ExecContext(r.Context(),
		"UPDATE vendors SET status = $1 WHERE id = $2", state, r.PathValue("id"))
	if err != nil {
		log.Printf("update vendor status: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": failure})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": success})
}

func (s *OperationsService) approveVendor(w http.ResponseWriter, r *http.Request) {
	s.setVendorStatus(w, r, "approved", "Vendor approved successfully", "Server error approving vendor")
}

func (s *OperationsService) rejectVendor(w http.ResponseWriter, r *http.Request) {
	s.setVendorStatus(w, r, "rejected", "Vendor rejected successfully", "Server error rejecting vendor")
}

func (s *OperationsService) deleteVendor(w http.ResponseWriter, r *http.Request) {
	_, err := s.db.ExecContext(r.Context(), "DELETE FROM vendors WHERE id = $1", r.PathValue("id"))
	if err != nil {
		log.Printf("delete vendor: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Error deleting vendor"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Vendor deleted successfully"})
}

func (s *OperationsService) listUsers(w http.ResponseWriter, r *http.Request) {
	s.queryRows(w, r, `
		SELECT id, name, email, is_admin, created_at
		FROM users
		WHERE COALESCE(is_admin, false) = false
		ORDER BY id DESC`,
		http.StatusInternalServerError, map[string]string{"error": "Failed to fetch users"})
}

func (s *OperationsService) getUserByID(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, name, email, is_admin, created_at
		FROM users
		WHERE id = $1`, r.PathValue("id"))
	if err != nil {
		log.Printf("fetch user by id: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch user"})
		return
	}
	users, err := collectManagementRows(rows)
	if err != nil {
		log.Printf("scan user by id: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch user"})
		return
	}
	if len(users) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "User not found"})
		return
	}
	writeJSON(w, http.StatusOK, users[0])
}

func (s *OperationsService) userSummary(w http.ResponseWriter, r *http.Request) {
	var total int64
	err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM users
		WHERE COALESCE(is_admin, false) = false`).Scan(&total)
	if err != nil {
		log.Printf("fetch user summary: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch user summary"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"totalUsers": total})
}

func (s *OperationsService) searchUsers(w http.ResponseWriter, r *http.Request) {
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(query) < 4 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Search query must be at least 4 characters long"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, name, email, created_at
		FROM users
		WHERE COALESCE(is_admin, false) = false
		  AND (LOWER(email) LIKE $1
		       OR LOWER(COALESCE(name, '')) LIKE $1
		       OR CAST(id AS TEXT) = $2)
		ORDER BY
		  CASE
		    WHEN LOWER(email) = $3 THEN 0
		    WHEN LOWER(COALESCE(name, '')) = $3 THEN 1
		    WHEN CAST(id AS TEXT) = $2 THEN 2
		    ELSE 3
		  END,
		  created_at DESC
		LIMIT 10`,
		"%"+query+"%", query, query)
	if err != nil {
		log.Printf("search users: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to search users"})
		return
	}
	users, err := collectManagementRows(rows)
	if err != nil {
		log.Printf("scan users: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to search users"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *OperationsService) deleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		log.Printf("begin user deletion: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete user"})
		return
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var isAdmin sql.NullBool
	err = tx.QueryRowContext(r.Context(), `
		SELECT id, email, is_admin FROM users WHERE id = $1 FOR UPDATE`, id).
		Scan(new(any), new(sql.NullString), &isAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "User not found"})
		return
	}
	if err != nil {
		log.Printf("read user before deletion: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete user"})
		return
	}
	if isAdmin.Valid && isAdmin.Bool {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Admin accounts cannot be deleted from this tool"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		DELETE FROM password_reset_tokens WHERE user_id = $1 AND user_type = 'user'`, id); err != nil {
		log.Printf("delete user reset tokens: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete user"})
		return
	}
	var deletedID any
	var deletedEmail sql.NullString
	if err := tx.QueryRowContext(r.Context(),
		"DELETE FROM users WHERE id = $1 RETURNING id, email", id,
	).Scan(&deletedID, &deletedEmail); err != nil {
		log.Printf("delete user record: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete user"})
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("commit user deletion: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete user"})
		return
	}
	committed = true
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "User deleted successfully",
		"user":    map[string]any{"id": deletedID, "email": nullString(deletedEmail)},
	})
}

func (s *OperationsService) promoteUser(w http.ResponseWriter, r *http.Request) {
	var id any
	var email, role sql.NullString
	err := s.db.QueryRowContext(r.Context(),
		"UPDATE users SET role = 'admin' WHERE id = $1 RETURNING id, email, role",
		r.PathValue("id"),
	).Scan(&id, &email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "User not found"})
		return
	}
	if err != nil {
		log.Printf("promote user: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to promote user"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "User promoted to admin",
		"user": map[string]any{
			"id": id, "email": nullString(email), "role": nullString(role),
		},
	})
}

func nullString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func (s *OperationsService) listCategories(w http.ResponseWriter, r *http.Request) {
	s.queryRows(w, r, `
		SELECT c.*, COUNT(p.id)::int AS product_count
		FROM categories c
		LEFT JOIN products p ON c.name = p.category
		GROUP BY c.id
		ORDER BY c.id ASC`,
		http.StatusInternalServerError, map[string]string{"error": "Failed to fetch categories"})
}

type categoryInput struct {
	Name     string `json:"name"`
	ImageURL string `json:"image_url"`
}

func (s *OperationsService) createCategory(w http.ResponseWriter, r *http.Request) {
	var input categoryInput
	if !s.decodeManagementInput(w, r, &input) {
		return
	}
	if input.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Category name is required"})
		return
	}
	var query string
	var args []any
	if input.ImageURL == "" {
		query, args = "INSERT INTO categories (name) VALUES ($1) RETURNING *", []any{input.Name}
	} else {
		query, args = "INSERT INTO categories (name, image_url) VALUES ($1, $2) RETURNING *", []any{input.Name, input.ImageURL}
	}
	row, err := queryOneManagement(r, s.db, query, args...)
	if err != nil {
		log.Printf("create category: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Failed to create category", "details": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (s *OperationsService) updateCategory(w http.ResponseWriter, r *http.Request) {
	var input categoryInput
	if !s.decodeManagementInput(w, r, &input) {
		return
	}
	if input.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Category name is required"})
		return
	}
	var query string
	var args []any
	if input.ImageURL == "" {
		query, args = "UPDATE categories SET name = $1 WHERE id = $2 RETURNING *", []any{input.Name, r.PathValue("id")}
	} else {
		query, args = "UPDATE categories SET name = $1, image_url = $2 WHERE id = $3 RETURNING *", []any{input.Name, input.ImageURL, r.PathValue("id")}
	}
	row, err := queryOneManagement(r, s.db, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Category not found"})
		return
	}
	if err != nil {
		log.Printf("update category: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Failed to update category", "details": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *OperationsService) deleteCategory(w http.ResponseWriter, r *http.Request) {
	_, err := queryOneManagement(r, s.db,
		"DELETE FROM categories WHERE id = $1 RETURNING id", r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Category not found"})
		return
	}
	if err != nil {
		log.Printf("delete category: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete category"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Category deleted successfully"})
}

func (s *OperationsService) listOrders(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT
			o.id AS order_id,
			o.status,
			o.total_amount,
			o.created_at,
			u.id AS user_id,
			u.name AS user_name,
			u.email AS user_email,
			json_agg(json_build_object(
				'product_id', p.id,
				'product_name', p.name,
				'quantity', oi.quantity,
				'price', oi.price
			)) AS items
		FROM orders o
		JOIN users u ON o.user_id = u.id
		JOIN order_items oi ON o.id = oi.order_id
		JOIN products p ON oi.product_id = p.id
		GROUP BY o.id, u.id
		ORDER BY o.created_at DESC`)
	if err != nil {
		log.Printf("fetch admin orders: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch orders"})
		return
	}
	orders, err := collectManagementRows(rows)
	if err != nil {
		log.Printf("scan admin orders: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch orders"})
		return
	}
	for _, order := range orders {
		if raw, ok := order["items"].(string); ok {
			var items any
			if json.Unmarshal([]byte(raw), &items) == nil {
				order["items"] = items
			}
		}
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *OperationsService) updateOrderStatus(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status any `json:"status"`
	}
	if !decodeManagementJSON(w, r, &input) {
		return
	}
	order, err := queryOneManagement(r, s.db,
		"UPDATE orders SET status = $1 WHERE id = $2 RETURNING *", input.Status, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Order not found"})
		return
	}
	if err != nil {
		log.Printf("update order status: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update order"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Order status updated", "order": order})
}

func (s *OperationsService) listHeroSlides(w http.ResponseWriter, r *http.Request) {
	s.queryRows(w, r,
		"SELECT * FROM hero_slides ORDER BY order_index ASC, created_at DESC",
		http.StatusInternalServerError, map[string]string{"error": "Failed to fetch hero slides"})
}

type heroSlideInput struct {
	Title      any `json:"title"`
	Subtitle   any `json:"subtitle"`
	ImageURL   any `json:"image_url"`
	ButtonText any `json:"button_text"`
	ButtonLink any `json:"button_link"`
	OrderIndex any `json:"order_index"`
}

func (s *OperationsService) createHeroSlide(w http.ResponseWriter, r *http.Request) {
	var input heroSlideInput
	if !s.decodeManagementInput(w, r, &input) {
		return
	}
	imageURL := stringValue(input.ImageURL)
	if imageURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Image is required"})
		return
	}
	orderIndex := parseOrderIndex(input.OrderIndex)
	row, err := queryOneManagement(r, s.db, `
		INSERT INTO hero_slides
			(title, subtitle, image_url, button_text, button_link, order_index)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING *`,
		input.Title, input.Subtitle, imageURL,
		defaultString(input.ButtonText, "Shop Now"),
		defaultString(input.ButtonLink, "/products"),
		orderIndex,
	)
	if err != nil {
		log.Printf("create hero slide: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (s *OperationsService) updateHeroSlide(w http.ResponseWriter, r *http.Request) {
	var input map[string]any
	if !s.decodeManagementInput(w, r, &input) {
		return
	}
	allowed := []string{"title", "subtitle", "image_url", "button_text", "button_link", "order_index", "is_active"}
	assignments := make([]string, 0, len(allowed)+1)
	args := make([]any, 0, len(allowed)+1)
	for _, key := range allowed {
		value, exists := input[key]
		if !exists {
			continue
		}
		if key == "order_index" {
			value = parseOrderIndex(value)
		}
		args = append(args, value)
		assignments = append(assignments, fmt.Sprintf("%s = $%d", key, len(args)))
	}
	if len(args) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Slide not found"})
		return
	}
	assignments = append(assignments, "updated_at = now()")
	args = append(args, r.PathValue("id"))
	query := "UPDATE hero_slides SET " + strings.Join(assignments, ", ") +
		fmt.Sprintf(" WHERE id = $%d RETURNING *", len(args))
	row, err := queryOneManagement(r, s.db, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Slide not found"})
		return
	}
	if err != nil {
		log.Printf("update hero slide: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *OperationsService) deleteHeroSlide(w http.ResponseWriter, r *http.Request) {
	_, err := queryOneManagement(r, s.db,
		"DELETE FROM hero_slides WHERE id = $1 RETURNING id", r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Slide not found"})
		return
	}
	if err != nil {
		log.Printf("delete hero slide: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Slide deleted successfully"})
}

func queryOneManagement(r *http.Request, db *sql.DB, query string, args ...any) (map[string]any, error) {
	rows, err := db.QueryContext(r.Context(), query, args...)
	if err != nil {
		return nil, err
	}
	result, err := collectManagementRows(rows)
	if err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, sql.ErrNoRows
	}
	return result[0], nil
}

func collectManagementRows(rows *sql.Rows) ([]map[string]any, error) {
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
		row := make(map[string]any, len(columns))
		for i, value := range values {
			if bytes, ok := value.([]byte); ok {
				row[columns[i]] = string(bytes)
			} else {
				row[columns[i]] = value
			}
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func decodeManagementJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	if err := decoder.Decode(destination); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	return true
}

func (s *OperationsService) decodeManagementInput(w http.ResponseWriter, r *http.Request, destination any) bool {
	if !mediaUploadRequest(r) {
		return decodeManagementJSON(w, r, destination)
	}
	const maxBody = 128 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(32 << 20); err != nil || r.MultipartForm == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	input := make(map[string]any, len(r.MultipartForm.Value)+1)
	for key, values := range r.MultipartForm.Value {
		if len(values) > 0 {
			input[key] = values[0]
		}
	}
	uploaded, err := integrations.UploadMultipart(r.Context(), r.MultipartForm.File, s.media)
	if err != nil {
		writeAdminMediaError(w, err)
		return false
	}
	for _, field := range []string{"image", "main_image"} {
		if images := uploaded[field]; len(images) > 0 {
			input["image_url"] = images[0]
		}
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	if err := json.Unmarshal(encoded, destination); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return false
	}
	return true
}

func mediaUploadRequest(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "multipart/form-data"
}

func writeMediaUploadUnavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Media upload support is not configured"})
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func defaultString(value any, fallback string) string {
	if value == nil || stringValue(value) == "" {
		return fallback
	}
	return stringValue(value)
}

func parseOrderIndex(value any) int64 {
	switch typed := value.(type) {
	case json.Number:
		if result, err := typed.Int64(); err == nil {
			return result
		}
	case float64:
		return int64(typed)
	case int:
		return int64(typed)
	case string:
		// Match parseInt semantics for a numeric prefix, while rejecting empty input.
		for end := len(typed); end > 0; end-- {
			if result, err := strconv.ParseInt(typed[:end], 10, 64); err == nil {
				return result
			}
		}
	}
	return 0
}
