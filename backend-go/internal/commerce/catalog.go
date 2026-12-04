package commerce

import (
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
)

func (s *Service) listProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT p.*, v.legal_name AS vendor_name, v.company_name
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'approved'
		ORDER BY p.created_at DESC
		LIMIT 200
	`)
	if err != nil {
		log.Printf("list products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	result, err := scanRows(rows)
	if err != nil {
		log.Printf("scan products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) getProductByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseFloat(r.PathValue("id"), 64)
	if err != nil || id == 0 || math.IsNaN(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid product id"})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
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
	`, id)
	if err != nil {
		log.Printf("fetch product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	result, err := scanRows(rows)
	if err != nil {
		log.Printf("scan product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error"})
		return
	}
	if len(result) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found or not available"})
		return
	}
	writeJSON(w, http.StatusOK, result[0])
}

func (s *Service) searchAndFilterProducts(w http.ResponseWriter, r *http.Request) {
	query := `
		SELECT p.*, v.legal_name AS vendor_name
		FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'approved'
	`
	values := make([]any, 0, 4)
	addFilter := func(clause string, value any) {
		values = append(values, value)
		query += " AND " + clause + " $" + strconv.Itoa(len(values))
	}

	params := r.URL.Query()
	if name := params.Get("name"); name != "" {
		addFilter("LOWER(p.name) LIKE", "%"+strings.ToLower(name)+"%")
	}
	if category := params.Get("category"); category != "" {
		addFilter("LOWER(p.category) =", strings.ToLower(category))
	}
	if minPrice := params.Get("minPrice"); minPrice != "" {
		addFilter("p.price >=", minPrice)
	}
	if maxPrice := params.Get("maxPrice"); maxPrice != "" {
		addFilter("p.price <=", maxPrice)
	}
	if params.Get("is_hot_deal") == "true" {
		query += " AND p.is_hot_deal = true"
	}

	rows, err := s.db.QueryContext(r.Context(), query, values...)
	if err != nil {
		log.Printf("search products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to search/filter"})
		return
	}
	result, err := scanRows(rows)
	if err != nil {
		log.Printf("scan searched products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to search/filter"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) listProductCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT c.*, COUNT(p.id)::int AS product_count
		FROM categories c
		LEFT JOIN products p ON c.name = p.category
		GROUP BY c.id
		ORDER BY c.id ASC
	`)
	if err != nil {
		log.Printf("fetch product categories: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch categories"})
		return
	}
	result, err := scanRows(rows)
	if err != nil {
		log.Printf("scan product categories: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch categories"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
