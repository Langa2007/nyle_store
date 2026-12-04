package vendor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
)

var errMediaUploadUnavailable = integrations.ErrNotConfigured

var productFields = []string{
	"name", "description", "price", "stock", "category", "image_url", "sku", "weight", "dimensions",
	"shipping_cost", "free_shipping_threshold", "product_type", "attributes",
	"original_price", "features", "warranty_info", "shipping_info", "return_policy",
	"specifications", "tags", "brand", "color", "material", "estimated_delivery_days",
	"meta_title", "meta_description", "is_featured", "is_bestseller", "discount_percentage",
	"is_deal_requested",
}

var jsonProductFields = map[string]bool{
	"attributes": true, "features": true, "specifications": true, "tags": true,
}

func (s *Service) createProduct(w http.ResponseWriter, r *http.Request) {
	input, err := s.readInput(w, r)
	if err != nil {
		if errors.Is(err, errMediaUploadUnavailable) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Media upload support is not configured"})
		} else if errors.Is(err, integrations.ErrInvalidImage) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported image upload"})
		} else if errors.Is(err, integrations.ErrUploadFailed) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Image upload failed"})
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		}
		return
	}
	variants, _, err := decodeVariantData(input["variant_data"])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid variant_data"})
		return
	}
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	name, _ := input["name"].(string)
	if strings.TrimSpace(name) == "" || input["price"] == nil || input["price"] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Product name and price are required"})
		return
	}
	price := parseFloat(input["price"], math.NaN())
	if math.IsNaN(price) || math.IsInf(price, 0) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Product name and price are required"})
		return
	}

	submit := parseBool(input["submit_for_approval"])
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		log.Printf("begin vendor product create: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create product"})
		return
	}
	defer tx.Rollback()

	var planType, status string
	var current, maximum int
	var trusted bool
	err = tx.QueryRowContext(r.Context(), `SELECT plan_type, max_products, current_approved_count,
		is_trusted_vendor, status FROM vendors WHERE id = $1 FOR UPDATE`, vendorID).
		Scan(&planType, &maximum, &current, &trusted, &status)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Vendor not found"})
		return
	}
	if err != nil {
		log.Printf("read vendor product limit: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Server error checking product limits"})
		return
	}
	_ = planType
	if !trusted && current >= maximum {
		writeProductLimit(w, current, maximum)
		return
	}
	if submit && status != "approved" {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error":   "Vendor account not approved",
			"message": "Your vendor account needs to be approved before submitting products",
		})
		return
	}

	initialStatus := "draft"
	var submittedAt, approvedAt any
	dealStatus := "none"
	if parseBool(input["is_deal_requested"]) {
		dealStatus = "pending"
	}
	if submit {
		if trusted {
			initialStatus = "approved"
			approvedAt = time.Now()
		} else {
			initialStatus = "pending"
			submittedAt = time.Now()
		}
	}

	columns := []string{
		"name", "description", "price", "stock", "category", "image_url", "vendor_id",
		"sku", "weight", "dimensions", "shipping_cost", "free_shipping_threshold",
		"product_type", "attributes", "gallery_images", "status", "created_by",
		"submitted_at", "approved_at", "original_price", "features", "warranty_info",
		"shipping_info", "return_policy", "specifications", "tags", "brand", "color",
		"material", "estimated_delivery_days", "meta_title", "meta_description",
		"is_featured", "is_bestseller", "discount_percentage", "is_deal_requested", "deal_status",
	}
	values := []any{
		name, input["description"], price, parseInt(input["stock"], 0), input["category"], input["image_url"],
		vendorID, input["sku"], nullableNumber(input["weight"]), input["dimensions"],
		parseFloat(input["shipping_cost"], 0), nullableNumber(input["free_shipping_threshold"]),
		defaultString(input["product_type"], "simple"), jsonValue(input["attributes"]),
		galleryURLs(input["gallery_images"]), initialStatus, "vendor", submittedAt, approvedAt,
		nullableNumber(input["original_price"]), jsonValue(input["features"]), input["warranty_info"],
		input["shipping_info"], input["return_policy"], jsonValue(input["specifications"]),
		jsonValue(input["tags"]), input["brand"], input["color"], input["material"],
		parseInt(input["estimated_delivery_days"], 3), input["meta_title"], input["meta_description"],
		parseBool(input["is_featured"]), parseBool(input["is_bestseller"]),
		parseFloat(input["discount_percentage"], 0), parseBool(input["is_deal_requested"]), dealStatus,
	}
	product, err := insertReturning(r.Context(), tx, columns, values)
	if err != nil {
		log.Printf("insert vendor product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create product", "details": err.Error()})
		return
	}
	if err := persistVariants(r.Context(), tx, product["id"], variants, price, parseInt(input["stock"], 0)); err != nil {
		log.Printf("insert vendor product variants: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create product", "details": err.Error()})
		return
	}
	if initialStatus == "approved" {
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE vendors SET current_approved_count = current_approved_count + 1 WHERE id = $1", vendorID); err != nil {
			log.Printf("increment approved product count: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create product", "details": err.Error()})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("commit vendor product create: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create product", "details": err.Error()})
		return
	}
	next := "Submit for approval when ready"
	if initialStatus == "pending" {
		next = "Your product is awaiting admin approval"
	} else if initialStatus == "approved" {
		next = "Product is live on the store"
	}
	message := "Product saved as draft"
	if initialStatus == "pending" {
		message = "Product submitted for approval"
	} else if initialStatus == "approved" {
		message = "Product created and approved"
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":    message,
		"product":    product,
		"status":     initialStatus,
		"next_steps": next,
	})
}

func (s *Service) listProducts(w http.ResponseWriter, r *http.Request) {
	s.listProductsWithStatus(w, r, r.URL.Query().Get("status"))
}

func (s *Service) listDrafts(w http.ResponseWriter, r *http.Request) {
	s.listProductsWithStatus(w, r, "draft")
}

func (s *Service) listPending(w http.ResponseWriter, r *http.Request) {
	s.listProductsWithStatus(w, r, "pending")
}

func (s *Service) listProductsWithStatus(w http.ResponseWriter, r *http.Request, status string) {
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	page, limit := positiveQueryInt(r.URL.Query(), "page", 1), positiveQueryInt(r.URL.Query(), "limit", 20)
	offset := (page - 1) * limit
	baseQuery := `SELECT p.*, COUNT(pv.id) AS variant_count, COALESCE(SUM(pv.stock), p.stock) AS total_stock
		FROM products p LEFT JOIN product_variants pv ON p.id = pv.product_id WHERE p.vendor_id = $1`
	countQuery := "SELECT COUNT(*) FROM products WHERE vendor_id = $1"
	args := []any{vendorID}
	countArgs := []any{vendorID}
	if status != "" {
		args = append(args, status)
		countArgs = append(countArgs, status)
		baseQuery += " AND p.status = $2"
		countQuery += " AND status = $2"
	}
	baseQuery += fmt.Sprintf(" GROUP BY p.id ORDER BY p.created_at DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := s.db.QueryContext(r.Context(), baseQuery, args...)
	if err != nil {
		log.Printf("list vendor products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch products"})
		return
	}
	products, err := scanRows(rows)
	if err != nil {
		log.Printf("scan vendor products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch products"})
		return
	}
	var total int
	if err := s.db.QueryRowContext(r.Context(), countQuery, countArgs...).Scan(&total); err != nil {
		log.Printf("count vendor products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch products"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"products": products,
		"pagination": map[string]int{
			"page": page, "limit": limit, "total": total,
			"pages": int(math.Ceil(float64(total) / float64(limit))),
		},
	})
}

func (s *Service) updateProduct(w http.ResponseWriter, r *http.Request) {
	input, err := s.readInput(w, r)
	if err != nil {
		if errors.Is(err, errMediaUploadUnavailable) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Media upload support is not configured"})
		} else if errors.Is(err, integrations.ErrInvalidImage) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported image upload"})
		} else if errors.Is(err, integrations.ErrUploadFailed) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Image upload failed"})
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		}
		return
	}
	variants, hasVariants, err := decodeVariantData(input["variant_data"])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid variant_data"})
		return
	}
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	id := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		log.Printf("begin vendor product update: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product"})
		return
	}
	defer tx.Rollback()
	var currentStatus string
	err = tx.QueryRowContext(r.Context(),
		"SELECT status FROM products WHERE id = $1 AND vendor_id = $2 FOR UPDATE", id, vendorID).Scan(&currentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found or not owned by you"})
		return
	}
	if err != nil {
		log.Printf("check vendor product ownership: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product"})
		return
	}
	reapproval := parseBool(input["require_reapproval"])
	if currentStatus == "approved" && !reapproval {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error":   "Approved products require re-approval",
			"message": "Set require_reapproval=true to update an approved product.",
		})
		return
	}
	sets, values := make([]string, 0), make([]any, 0)
	for _, field := range productFields {
		value, exists := input[field]
		if !exists {
			continue
		}
		if field == "name" && strings.TrimSpace(fmt.Sprint(value)) == "" {
			continue
		}
		sets = append(sets, fmt.Sprintf("%s = $%d", field, len(values)+1))
		values = append(values, updateValue(field, value))
	}
	if gallery, exists := input["gallery_images"]; exists {
		sets = append(sets, fmt.Sprintf("gallery_images = $%d", len(values)+1))
		values = append(values, galleryURLs(gallery))
	}
	if status, exists := input["update_status"]; exists {
		next := fmt.Sprint(status)
		if next != "draft" && next != "pending" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid status update"})
			return
		}
		sets = append(sets, fmt.Sprintf("status = $%d", len(values)+1))
		values = append(values, next)
		if next == "pending" {
			sets = append(sets, "submitted_at = NOW()")
		}
	}
	if currentStatus == "approved" && reapproval {
		sets = append(sets, "status = 'pending'", "submitted_at = NOW()")
		if _, err := tx.ExecContext(r.Context(),
			"UPDATE vendors SET current_approved_count = current_approved_count - 1 WHERE id = $1", vendorID); err != nil {
			log.Printf("decrement approved product count: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product", "details": err.Error()})
			return
		}
	}
	if len(sets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No fields to update"})
		return
	}
	values = append(values, id, vendorID)
	query := fmt.Sprintf("UPDATE products SET %s, updated_at = NOW() WHERE id = $%d AND vendor_id = $%d RETURNING *",
		strings.Join(sets, ", "), len(values)-1, len(values))
	product, err := queryOneReturning(r.Context(), tx, query, values...)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		log.Printf("update vendor product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product", "details": err.Error()})
		return
	}
	if hasVariants {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM product_variants WHERE product_id = $1", id); err != nil {
			log.Printf("delete existing vendor product variants: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product", "details": err.Error()})
			return
		}
		if err := persistVariants(r.Context(), tx, product["id"], variants, product["price"], parseInt(product["stock"], 0)); err != nil {
			log.Printf("insert updated vendor product variants: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product", "details": err.Error()})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("commit vendor product update: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to update product", "details": err.Error()})
		return
	}
	var statusChange any
	if status, exists := input["update_status"]; exists {
		statusChange = "Status changed to " + fmt.Sprint(status)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Product updated successfully", "product": product, "status_change": statusChange,
	})
}

func (s *Service) submitForApproval(w http.ResponseWriter, r *http.Request) {
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	id := r.PathValue("id")
	var status string
	err := s.db.QueryRowContext(r.Context(), "SELECT status FROM products WHERE id = $1 AND vendor_id = $2",
		id, vendorID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found or not owned by you"})
		return
	}
	if err != nil {
		log.Printf("read product submission state: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to submit product for approval"})
		return
	}
	if status != "draft" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Product cannot be submitted. Current status: " + status})
		return
	}
	product, err := queryOneReturning(r.Context(), s.db,
		"UPDATE products SET status = 'pending', submitted_at = NOW() WHERE id = $1 AND vendor_id = $2 RETURNING *",
		id, vendorID)
	if err != nil {
		log.Printf("submit vendor product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to submit product for approval"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Product submitted for admin approval", "product": product})
}

func (s *Service) deleteProduct(w http.ResponseWriter, r *http.Request) {
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	product, err := queryOneReturning(r.Context(), s.db,
		"DELETE FROM products WHERE id = $1 AND vendor_id = $2 RETURNING *", r.PathValue("id"), vendorID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found or not owned by you"})
		return
	}
	if err != nil {
		log.Printf("delete vendor product: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to delete product"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Product deleted", "product": product})
}

func (s *Service) productStats(w http.ResponseWriter, r *http.Request) {
	vendorID, ok := vendorID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Vendor authentication failed"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT status, COUNT(*) AS count, SUM(stock) AS total_stock,
		AVG(price) AS avg_price FROM products WHERE vendor_id = $1 GROUP BY status`, vendorID)
	if err != nil {
		log.Printf("vendor product stats: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch product stats"})
		return
	}
	stats, err := scanRows(rows)
	if err != nil {
		log.Printf("scan vendor product stats: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch product stats"})
		return
	}
	var planType string
	var maximum, used int
	var trusted bool
	err = s.db.QueryRowContext(r.Context(), `SELECT plan_type, max_products, current_approved_count,
		is_trusted_vendor FROM vendors WHERE id = $1`, vendorID).
		Scan(&planType, &maximum, &used, &trusted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("read vendor stats limits: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch product stats"})
		return
	}
	var vendor any
	if err == nil {
		vendor = map[string]any{
			"plan_type": planType, "max_products": maximum,
			"current_approved_count": used, "is_trusted_vendor": trusted,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats": stats, "vendor": vendor,
		"limits": map[string]int{"used": used, "max": maximum, "remaining": maximum - used},
	})
}

func writeProductLimit(w http.ResponseWriter, current, maximum int) {
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":   "Product limit reached",
		"message": fmt.Sprintf("You have reached your limit of %d approved products. Upgrade your plan to add more.", maximum),
		"current": current, "max": maximum,
	})
}

func decodeVariantData(value any) ([]map[string]any, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	if text, ok := value.(string); ok {
		if strings.TrimSpace(text) == "" {
			return nil, false, nil
		}
		var variants []map[string]any
		if err := json.Unmarshal([]byte(text), &variants); err != nil {
			return nil, true, err
		}
		return variants, true, nil
	}
	switch typed := value.(type) {
	case []map[string]any:
		return typed, true, nil
	case []any:
		variants := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			variant, ok := item.(map[string]any)
			if !ok {
				return nil, true, errors.New("variant must be an object")
			}
			variants = append(variants, variant)
		}
		return variants, true, nil
	default:
		return nil, true, errors.New("variant_data must be an array")
	}
}

func persistVariants(ctx context.Context, tx *sql.Tx, productID any, variants []map[string]any, basePrice any, baseStock int) error {
	for index, variant := range variants {
		sku := strings.TrimSpace(fmt.Sprint(variant["sku"]))
		if sku == "" || sku == "<nil>" {
			sku = fmt.Sprintf("VAR-%v-%d-%d", productID, time.Now().UnixNano(), index)
		}
		price := variant["price"]
		if !variantValuePresent(price) {
			price = basePrice
		}
		stock := variant["stock"]
		if !variantValuePresent(stock) {
			stock = baseStock
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_variants
			(product_id, sku, price, stock, attributes, image_url)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			productID, sku, nullableNumber(price), parseInt(stock, baseStock), jsonValue(variant["attributes"]), variant["image_url"]); err != nil {
			return err
		}
	}
	return nil
}

func variantValuePresent(value any) bool {
	if value == nil {
		return false
	}
	if boolean, ok := value.(bool); ok {
		return boolean
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" || text == "<nil>" {
		return false
	}
	if number, err := strconv.ParseFloat(text, 64); err == nil && number == 0 {
		return false
	}
	return true
}

func vendorID(r *http.Request) (string, bool) {
	claims, ok := auth.ClaimsFromRequest(r)
	if !ok {
		return "", false
	}
	value, ok := claims["vendor_id"]
	if !ok || value == nil {
		return "", false
	}
	id := strings.TrimSpace(fmt.Sprint(value))
	return id, id != "" && id != "<nil>"
}

func (s *Service) readInput(w http.ResponseWriter, r *http.Request) (map[string]any, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		const maxBody = 128 << 20
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return nil, err
		}
		if r.MultipartForm == nil {
			return nil, errors.New("invalid multipart body")
		}
		input := formValues(r.MultipartForm.Value)
		uploaded, err := integrations.UploadMultipart(r.Context(), r.MultipartForm.File, s.media)
		if err != nil {
			return nil, err
		}
		if images := uploaded["main_image"]; len(images) > 0 {
			input["image_url"] = images[0]
		}
		if images := uploaded["gallery_images"]; len(images) > 0 {
			existing := galleryURLs(input["gallery_images"])
			gallery := make([]string, 0, len(images)+4)
			if encoded, ok := existing.([]byte); ok {
				_ = json.Unmarshal(encoded, &gallery)
			}
			gallery = append(gallery, images...)
			input["gallery_images"] = gallery
		}
		return input, nil
	}
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		return formValues(url.Values(r.PostForm)), nil
	}
	input := map[string]any{}
	if r.Body == nil {
		return input, nil
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	return input, nil
}

func formValues(values url.Values) map[string]any {
	input := make(map[string]any, len(values))
	for key, entries := range values {
		if len(entries) == 1 {
			input[key] = entries[0]
		} else if len(entries) > 1 {
			input[key] = entries
		}
	}
	return input
}

func updateValue(field string, value any) any {
	switch {
	case jsonProductFields[field]:
		return jsonValue(value)
	case field == "price" || field == "weight" || field == "shipping_cost" ||
		field == "free_shipping_threshold" || field == "original_price" || field == "discount_percentage":
		return nullableNumber(value)
	case field == "stock" || field == "estimated_delivery_days":
		return parseInt(value, 0)
	case field == "is_featured" || field == "is_bestseller" || field == "is_deal_requested":
		return parseBool(value)
	default:
		return value
	}
}

func jsonValue(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		if strings.TrimSpace(text) == "" || text == "[object Object]" {
			return nil
		}
		var decoded any
		if json.Unmarshal([]byte(text), &decoded) != nil {
			return nil
		}
		value = decoded
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return encoded
}

func galleryURLs(value any) any {
	if value == nil {
		return nil
	}
	values := []any{}
	switch typed := value.(type) {
	case []any:
		values = typed
	case []string:
		for _, item := range typed {
			values = append(values, item)
		}
	default:
		values = append(values, typed)
	}
	urls := make([]string, 0, len(values))
	for _, item := range values {
		if text, ok := item.(string); ok && strings.HasPrefix(text, "http") {
			urls = append(urls, text)
		}
	}
	if len(urls) == 0 {
		return nil
	}
	encoded, _ := json.Marshal(urls)
	return encoded
}

func parseFloat(value any, fallback float64) float64 {
	if value == nil {
		return fallback
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return fallback
	}
	return n
}

func nullableNumber(value any) any {
	if value == nil || value == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return parsed
}

func parseInt(value any, fallback int) int {
	if value == nil || value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
	if err != nil {
		return fallback
	}
	return parsed
}

func parseBool(value any) bool {
	if value == true {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(value)), "true")
}

func positiveQueryInt(query url.Values, key string, fallback int) int {
	value, err := strconv.Atoi(query.Get(key))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}

func defaultString(value any, fallback string) string {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return fallback
	}
	return text
}

func insertReturning(ctx context.Context, tx *sql.Tx, columns []string, values []any) (map[string]any, error) {
	quoted := make([]string, len(columns))
	placeholders := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = column
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}
	query := fmt.Sprintf("INSERT INTO products (%s) VALUES (%s) RETURNING *",
		strings.Join(quoted, ", "), strings.Join(placeholders, ", "))
	return queryOneReturning(ctx, tx, query, values...)
}

type rowQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func queryOneReturning(ctx context.Context, db rowQueryer, query string, args ...any) (map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	return scanCurrentRow(rows)
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	result := make([]map[string]any, 0)
	for rows.Next() {
		item, err := scanCurrentRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func scanCurrentRow(rows *sql.Rows) (map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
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
		if value, ok := values[i].([]byte); ok {
			item[column] = string(value)
		} else {
			item[column] = values[i]
		}
	}
	return item, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("encode vendor response: %v", err)
	}
}
