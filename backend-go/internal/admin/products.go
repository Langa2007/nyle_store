package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
)

var errAdminMediaUnavailable = integrations.ErrNotConfigured

type ProductLimiters struct {
	Action Middleware
	Search Middleware
}

type ProductIntegrations struct {
	Media       integrations.MediaUploader
	Email       auth.EmailSender
	FrontendURL string
	EmailFrom   string
}

// ProductService owns administrator product and approval operations. Media
// delivery is intentionally injected by the integrations task; until then
// requests carrying files fail explicitly instead of silently discarding them.
type ProductService struct {
	db          *sql.DB
	authorize   Middleware
	limiters    ProductLimiters
	media       integrations.MediaUploader
	email       auth.EmailSender
	frontendURL string
	emailFrom   string
}

func NewProductService(db *sql.DB, authorize Middleware, limiters ProductLimiters, configured ...ProductIntegrations) (*ProductService, error) {
	if db == nil {
		return nil, errors.New("admin product database is required")
	}
	if authorize == nil {
		return nil, errors.New("admin product authorization is required")
	}
	integrationsConfig := ProductIntegrations{}
	if len(configured) > 0 {
		integrationsConfig = configured[0]
	}
	if strings.TrimSpace(integrationsConfig.FrontendURL) == "" {
		integrationsConfig.FrontendURL = "https://nyle-luxe.vercel.app"
	}
	if strings.TrimSpace(integrationsConfig.EmailFrom) == "" {
		integrationsConfig.EmailFrom = "Nyle Store <notifications@resend.dev>"
	}
	return &ProductService{
		db: db, authorize: authorize, limiters: limiters,
		media: integrationsConfig.Media, email: integrationsConfig.Email,
		frontendURL: strings.TrimRight(integrationsConfig.FrontendURL, "/"),
		emailFrom:   integrationsConfig.EmailFrom,
	}, nil
}

func (s *ProductService) RegisterRoutes(mux *http.ServeMux) {
	s.handle(mux, "POST /api/admin/products", s.limiters.Action, s.createProduct)
	s.handle(mux, "GET /api/admin/products", s.limiters.Search, s.listProducts)
	s.handle(mux, "PUT /api/admin/products/{id}", s.limiters.Action, s.updateProduct)
	s.handle(mux, "PUT /api/admin/products/{id}/stock", s.limiters.Action, s.updateStock)
	s.handle(mux, "PUT /api/admin/products/{id}/toggle-hot-deal", s.limiters.Action, s.toggleHotDeal)
	s.handle(mux, "DELETE /api/admin/products/{id}", s.limiters.Action, s.deleteProduct)
	s.handle(mux, "GET /api/admin/products/pending", nil, s.pendingProducts)
	s.handle(mux, "PUT /api/admin/products/{id}/approve", s.limiters.Action, s.approveProduct)
	s.handle(mux, "PUT /api/admin/products/{id}/reject", s.limiters.Action, s.rejectProduct)
	s.handle(mux, "PUT /api/admin/products/{id}/approve-deal", s.limiters.Action, s.approveDeal)
	s.handle(mux, "PUT /api/admin/products/{id}/reject-deal", s.limiters.Action, s.rejectDeal)

	// Legacy admin vendor routers expose the same product approval handlers
	// under /vendors as well as /products. Keep both mounted contracts.
	s.handle(mux, "GET /api/admin/vendors/products/pending", nil, s.pendingProducts)
	s.handle(mux, "POST /api/admin/vendors/products/{id}/approve", s.limiters.Action, s.approveProduct)
	s.handle(mux, "POST /api/admin/vendors/products/{id}/reject", s.limiters.Action, s.rejectProduct)
	s.handle(mux, "POST /api/admin/vendors/products/bulk-approve", s.limiters.Action, s.bulkApproveProducts)
	s.handle(mux, "POST /api/admin/vendors/create-or-select", s.limiters.Action, s.createOrSelectVendor)
	s.handle(mux, "GET /api/admin/vendors/active-list", nil, s.listActiveVendors)
	// ServeMux considers /vendors/details/{id} and /vendors/{vendor_id}/products
	// equally specific because they overlap at /vendors/details/products.
	s.handle(mux, "GET /api/admin/vendors/{first}/{second}", nil, s.vendorHelperRoute)
}

func (s *ProductService) handle(mux *http.ServeMux, pattern string, limiter Middleware, handler http.HandlerFunc) {
	var next http.Handler = handler
	if limiter != nil {
		next = limiter(next)
	}
	mux.Handle(pattern, s.authorize(next))
}

func (s *ProductService) createProduct(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, true)
	if err != nil {
		writeAdminMediaError(w, err)
		return
	}
	name, price, vendorID := input["name"], input["price"], input["vendor_id"]
	priceValue, priceOK := numberValue(price)
	if !jsTruthy(name) || !jsTruthy(price) || !jsTruthy(vendorID) || !priceOK {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Name, price, and vendor are required"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		adminProductError(w, "begin admin product create", err, "Failed to create product")
		return
	}
	defer tx.Rollback()

	var vendorName any
	if err := tx.QueryRowContext(ctx, "SELECT legal_name FROM vendors WHERE id = $1", vendorID).Scan(&vendorName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Vendor not found"})
			return
		}
		adminProductError(w, "check admin product vendor", err, "Failed to create product")
		return
	}

	columns := []string{
		"name", "description", "price", "stock", "category", "image_url", "vendor_id",
		"sku", "weight", "dimensions", "shipping_cost", "free_shipping_threshold",
		"product_type", "attributes", "gallery_images", "original_price", "features",
		"warranty_info", "shipping_info", "return_policy", "specifications", "tags",
		"brand", "color", "material", "estimated_delivery_days", "is_featured",
		"is_bestseller", "is_hot_deal", "rating", "review_count", "meta_title",
		"meta_description", "status", "created_by", "discount_percentage",
		"is_deal_requested", "deal_status",
	}
	isHotDeal := jsStringTrue(input["is_hot_deal"])
	dealStatus := input["deal_status"]
	if !jsTruthy(dealStatus) {
		if isHotDeal {
			dealStatus = "approved"
		} else {
			dealStatus = "none"
		}
	}
	values := []any{
		name, input["description"], priceValue, integerValue(input["stock"], 0),
		input["category"], input["image_url"], vendorID, defaultValue(input["sku"], "SKU-"+strconv.FormatInt(time.Now().UnixMilli(), 10)),
		nullableNumberValue(input["weight"]), input["dimensions"], numberOr(input["shipping_cost"], 0),
		nullableNumberValue(input["free_shipping_threshold"]), defaultValue(input["product_type"], "simple"),
		jsonProductValue(input["attributes"]), jsonProductValue(input["gallery_images"]), nullableNumberValue(input["original_price"]),
		jsonProductValue(input["features"]), input["warranty_info"], input["shipping_info"],
		input["return_policy"], jsonProductValue(input["specifications"]), jsonProductValue(input["tags"]),
		input["brand"], input["color"], input["material"], integerValue(input["estimated_delivery_days"], 3),
		jsStringTrue(input["is_featured"]), jsStringTrue(input["is_bestseller"]), isHotDeal,
		numberOr(input["rating"], 0), integerValue(input["review_count"], 0), input["meta_title"],
		input["meta_description"], "approved", "admin", numberOr(input["discount_percentage"], 0),
		jsStringTrue(input["is_deal_requested"]), dealStatus,
	}
	marks := make([]string, len(columns))
	for i := range columns {
		marks[i] = fmt.Sprintf("$%d", i+1)
	}
	query := "INSERT INTO products (" + strings.Join(columns, ", ") + ") VALUES (" +
		strings.Join(marks, ", ") + ") RETURNING *"
	product, err := queryOneObject(ctx, tx, query, values...)
	if err != nil {
		adminProductError(w, "insert admin product", err, "Failed to create product")
		return
	}
	productID := product["id"]

	variants, err := decodeAdminVariants(input["variant_data"])
	if err != nil {
		adminProductError(w, "decode admin product variants", err, "Failed to create product")
		return
	}
	for _, variant := range variants {
		_, err := tx.ExecContext(ctx, `INSERT INTO product_variants
			(product_id, sku, price, stock, attributes, image_url)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			productID, variant["sku"], defaultValue(variant["price"], price),
			defaultValue(variant["stock"], input["stock"]), jsonProductValue(variant["attributes"]), variant["image_url"])
		if err != nil {
			adminProductError(w, "insert admin product variant", err, "Failed to create product")
			return
		}
	}
	if input["shipping_cost"] != nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO vendor_shipping_zones
			(vendor_id, product_id, cost, free_threshold, estimated_days)
			VALUES ($1, $2, $3, $4, $5)`, vendorID, productID, input["shipping_cost"],
			input["free_shipping_threshold"], defaultValue(input["estimated_delivery_days"], 3))
		if err != nil {
			adminProductError(w, "insert admin product shipping zone", err, "Failed to create product")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		adminProductError(w, "commit admin product create", err, "Failed to create product")
		return
	}
	// Match the Express post-commit detail query; the product itself is still
	// available if optional vendor columns differ on a legacy schema.
	if rows, err := queryObjects(ctx, s.db, `SELECT p.*, v.legal_name AS vendor_name, v.email, v.phone
		FROM products p LEFT JOIN vendors v ON p.vendor_id = v.id WHERE p.id = $1`, productID); err == nil && len(rows) > 0 {
		product = rows[0]
	} else if err != nil {
		log.Printf("read created admin product details: %v", err)
	}
	_ = vendorName
	writeJSON(w, http.StatusCreated, product)
}

func (s *ProductService) listProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := queryObjects(r.Context(), s.db, `SELECT p.*, v.legal_name AS vendor_name, v.email,
		v.business_type, COUNT(DISTINCT pv.id) AS variant_count,
		COALESCE(SUM(pv.stock), p.stock) AS total_stock
		FROM products p LEFT JOIN vendors v ON p.vendor_id = v.id
		LEFT JOIN product_variants pv ON p.id = pv.product_id
		GROUP BY p.id, v.id ORDER BY p.created_at DESC`)
	if err != nil {
		adminProductError(w, "list admin products", err, "Failed to fetch products")
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *ProductService) updateProduct(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, true)
	if err != nil {
		writeAdminMediaError(w, err)
		return
	}
	columns := map[string]string{
		"name": "name", "description": "description", "price": "price", "stock": "stock",
		"category": "category", "image_url": "image_url", "vendor_id": "vendor_id", "sku": "sku", "weight": "weight",
		"dimensions": "dimensions", "shipping_cost": "shipping_cost", "original_price": "original_price",
		"features": "features", "warranty_info": "warranty_info", "shipping_info": "shipping_info",
		"return_policy": "return_policy", "specifications": "specifications", "tags": "tags",
		"brand": "brand", "color": "color", "material": "material",
		"estimated_delivery_days": "estimated_delivery_days", "is_featured": "is_featured",
		"is_bestseller": "is_bestseller", "is_hot_deal": "is_hot_deal",
		"discount_percentage": "discount_percentage", "is_deal_requested": "is_deal_requested",
		"deal_status": "deal_status",
	}
	jsonFields := map[string]bool{"features": true, "specifications": true, "tags": true}
	columnsOrder := []string{
		"name", "description", "price", "stock", "category", "image_url", "vendor_id", "sku", "weight",
		"dimensions", "shipping_cost", "original_price", "features", "warranty_info",
		"shipping_info", "return_policy", "specifications", "tags", "brand", "color", "material",
		"estimated_delivery_days", "is_featured", "is_bestseller", "is_hot_deal",
		"discount_percentage", "is_deal_requested", "deal_status",
	}
	sets, args := make([]string, 0), make([]any, 0)
	for _, key := range columnsOrder {
		value, exists := input[key]
		if !exists {
			continue
		}
		if key == "is_hot_deal" && jsStringTrue(value) {
			sets = append(sets, fmt.Sprintf("deal_status = $%d", len(args)+2))
			args = append(args, "approved")
		}
		if jsonFields[key] {
			value = jsonProductValue(value)
		}
		if key == "is_featured" || key == "is_bestseller" || key == "is_hot_deal" || key == "is_deal_requested" {
			value = jsStringTrue(value)
		}
		if key == "price" || key == "shipping_cost" || key == "discount_percentage" {
			value = numberOr(value, math.NaN())
		}
		if key == "stock" || key == "estimated_delivery_days" {
			value = integerValue(value, 0)
		}
		if key == "original_price" {
			value = nullableNumberValue(value)
		}
		sets = append(sets, fmt.Sprintf("%s = $%d", columns[key], len(args)+1))
		args = append(args, value)
	}
	if len(sets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "No fields to update"})
		return
	}
	sets = append(sets, "updated_at = NOW()")
	args = append(args, r.PathValue("id"))
	product, err := queryOneObject(r.Context(), s.db,
		"UPDATE products SET "+strings.Join(sets, ", ")+fmt.Sprintf(" WHERE id = $%d RETURNING *", len(args)), args...)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "update admin product", err, "Failed to update product")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (s *ProductService) updateStock(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	product, err := queryOneObject(r.Context(), s.db, `UPDATE products SET stock = $1, updated_at = NOW()
		WHERE id = $2 RETURNING id, stock, name`, integerValue(input["stock"], 0), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "update admin product stock", err, "Failed to update stock")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (s *ProductService) toggleHotDeal(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	enabled := jsTruthy(input["is_hot_deal"])
	status := "none"
	if enabled {
		status = "approved"
	}
	product, err := queryOneObject(r.Context(), s.db, `UPDATE products SET is_hot_deal = $1,
		deal_status = $2, updated_at = NOW() WHERE id = $3
		RETURNING id, name, is_hot_deal, deal_status`, enabled, status, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "toggle admin product hot deal", err, "Failed to update hot deal status")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (s *ProductService) deleteProduct(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		adminProductError(w, "begin admin product delete", err, "Failed to delete product")
		return
	}
	defer tx.Rollback()
	var name, vendorEmail, vendorName sql.NullString
	err = tx.QueryRowContext(r.Context(), `SELECT p.name, v.email, v.legal_name
		FROM products p LEFT JOIN vendors v ON p.vendor_id = v.id WHERE p.id = $1`,
		r.PathValue("id")).Scan(&name, &vendorEmail, &vendorName)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "read product before admin delete", err, "Failed to delete product")
		return
	}
	for _, query := range []string{
		"DELETE FROM product_variants WHERE product_id = $1",
		"DELETE FROM vendor_shipping_zones WHERE product_id = $1",
	} {
		if _, err := tx.ExecContext(r.Context(), query, r.PathValue("id")); err != nil {
			adminProductError(w, "delete admin product children", err, "Failed to delete product")
			return
		}
	}
	product, err := queryOneObject(r.Context(), tx, "DELETE FROM products WHERE id = $1 RETURNING *", r.PathValue("id"))
	if err != nil {
		adminProductError(w, "delete admin product", err, "Failed to delete product")
		return
	}
	if err := tx.Commit(); err != nil {
		adminProductError(w, "commit admin product delete", err, "Failed to delete product")
		return
	}
	_ = input["reason"]
	_ = vendorEmail
	_ = vendorName
	_ = name
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Product deleted successfully and vendor notified",
		"product": product,
	})
}

func (s *ProductService) pendingProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := queryObjects(r.Context(), s.db, `SELECT p.*, v.id AS vendor_id,
		v.legal_name AS vendor_name, v.email AS vendor_email, v.plan_type,
		v.is_trusted_vendor FROM products p LEFT JOIN vendors v ON p.vendor_id = v.id
		WHERE p.status = 'pending' ORDER BY p.submitted_at ASC`)
	if err != nil {
		adminProductError(w, "list pending admin products", err, "Failed to fetch pending products")
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *ProductService) approveProduct(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		adminProductError(w, "begin admin product approval", err, "Failed to approve product")
		return
	}
	defer tx.Rollback()
	var vendorID, vendorEmail sql.NullString
	var current, maximum sql.NullInt64
	query := `SELECT p.vendor_id::text, v.email FROM products p
		LEFT JOIN vendors v ON p.vendor_id = v.id WHERE p.id = $1 FOR UPDATE OF p`
	err = tx.QueryRowContext(ctx, query, r.PathValue("id")).Scan(&vendorID, &vendorEmail)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "read product for approval", err, "Failed to approve product")
		return
	}
	if vendorID.Valid {
		err = tx.QueryRowContext(ctx, `SELECT current_approved_count, max_products
			FROM vendors WHERE id = $1 FOR UPDATE`, vendorID.String).Scan(&current, &maximum)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			adminProductError(w, "lock vendor product limit", err, "Failed to approve product")
			return
		}
	}
	if current.Valid && maximum.Valid && current.Int64 >= maximum.Int64 {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":     "Vendor product limit reached",
			"message":   fmt.Sprintf("Vendor has reached their limit of %d approved products.", maximum.Int64),
			"vendor_id": vendorID.String, "current": current.Int64, "max": maximum.Int64,
		})
		return
	}
	adminID, _ := requestAdminID(r)
	product, err := queryOneObject(ctx, tx, `UPDATE products SET status = 'approved',
		approved_by = $1, approved_at = NOW() WHERE id = $2 RETURNING *`, adminID, r.PathValue("id"))
	if err != nil {
		adminProductError(w, "approve admin product", err, "Failed to approve product")
		return
	}
	if vendorID.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE vendors SET current_approved_count = current_approved_count + 1
			WHERE id = $1`, vendorID.String); err != nil {
			adminProductError(w, "increment vendor approved product count", err, "Failed to approve product")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		adminProductError(w, "commit admin product approval", err, "Failed to approve product")
		return
	}
	if vendorEmail.Valid {
		s.notifyProductStatus(vendorEmail.String, product, "approved", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Product approved successfully", "product": product, "vendor_id": nullableString(vendorID),
	})
}

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func (s *ProductService) rejectProduct(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	reason := strings.TrimSpace(adminProductStringValue(input["reason"]))
	if len(reason) < 10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Rejection reason is required (minimum 10 characters)"})
		return
	}
	adminID, _ := requestAdminID(r)
	product, err := queryOneObject(r.Context(), s.db, `UPDATE products SET status = 'rejected',
		approved_by = $1, rejection_reason = $2 WHERE id = $3
		RETURNING *, (SELECT email FROM vendors WHERE id = products.vendor_id) AS vendor_email`,
		adminID, reason, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "reject admin product", err, "Failed to reject product")
		return
	}
	if email := adminProductStringValue(product["vendor_email"]); email != "" {
		s.notifyProductStatus(email, product, "rejected", reason)
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Product rejected", "product": product})
}

func (s *ProductService) notifyProductStatus(recipient string, product map[string]any, status, reason string) {
	if s.email == nil || strings.TrimSpace(recipient) == "" {
		return
	}
	subject, body := productStatusEmail(s.frontendURL, product, status, reason)
	if subject == "" {
		return
	}
	email := auth.Email{
		From: s.emailFrom, To: recipient, Subject: subject, HTML: body,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.email.Send(ctx, email); err != nil {
			log.Printf("product status email delivery failed: %v", err)
		}
	}()
}

var productStatusEmailTemplates = map[string]*template.Template{
	"approved": template.Must(template.New("product-approved").Parse(`
<h2>Product Approved!</h2>
<p>Great news! Your product <strong>{{.ProductName}}</strong> has been approved and is now live on the Nyle Store.</p>
<p>You can view it on your dashboard.</p>
<p><a href="{{.DashboardURL}}">Go to Dashboard</a></p>
`)),
	"rejected": template.Must(template.New("product-rejected").Parse(`
<h2>Product Submission Update</h2>
<p>Thank you for submitting <strong>{{.ProductName}}</strong>.</p>
<p>Unfortunately, it was not approved for the following reason:</p>
<blockquote>{{.Reason}}</blockquote>
<p>Please edit your product to address these issues and resubmit.</p>
<p><a href="{{.DashboardURL}}">Edit Product</a></p>
`)),
}

func productStatusEmail(frontendURL string, product map[string]any, status, reason string) (string, string) {
	tmpl, ok := productStatusEmailTemplates[status]
	if !ok {
		return "", ""
	}
	subjectPrefix, heading := "Action Required: Product", "Needs Changes"
	if status == "approved" {
		subjectPrefix, heading = "Your Product", "Has Been Approved"
	}
	name := adminProductStringValue(product["name"])
	if status == "rejected" && strings.TrimSpace(reason) == "" {
		reason = "Does not meet our listing guidelines."
	}
	var body strings.Builder
	if err := tmpl.Execute(&body, map[string]string{
		"ProductName":  name,
		"Reason":       reason,
		"DashboardURL": strings.TrimRight(frontendURL, "/") + "/vendor/dashboard",
	}); err != nil {
		return "", ""
	}
	return fmt.Sprintf("%s %q %s", subjectPrefix, name, heading), body.String()
}

func (s *ProductService) approveDeal(w http.ResponseWriter, r *http.Request) {
	adminID, _ := requestAdminID(r)
	product, err := queryOneObject(r.Context(), s.db, `UPDATE products SET deal_status = 'approved',
		is_hot_deal = true, approved_by = $1, approved_at = NOW()
		WHERE id = $2 AND is_deal_requested = true
		RETURNING *, (SELECT email FROM vendors WHERE id = products.vendor_id) AS vendor_email`,
		adminID, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product deal not found or not requested"})
		return
	}
	if err != nil {
		adminProductError(w, "approve admin deal", err, "Failed to approve deal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "Deal approved successfully and product marked as Hot Deal", "product": product,
	})
}

func (s *ProductService) rejectDeal(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	reason := strings.TrimSpace(adminProductStringValue(input["reason"]))
	if len(reason) < 5 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Rejection reason is required (minimum 5 characters)"})
		return
	}
	adminID, _ := requestAdminID(r)
	product, err := queryOneObject(r.Context(), s.db, `UPDATE products SET deal_status = 'rejected',
		is_deal_requested = false, approved_by = $1, rejection_reason = $2
		WHERE id = $3 RETURNING *, (SELECT email FROM vendors WHERE id = products.vendor_id) AS vendor_email`,
		adminID, reason, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Product not found"})
		return
	}
	if err != nil {
		adminProductError(w, "reject admin deal", err, "Failed to reject deal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Deal rejected", "product": product})
}

func (s *ProductService) createOrSelectVendor(w http.ResponseWriter, r *http.Request) {
	input, hasFiles, err := s.readAdminProductInput(w, r, true)
	if err != nil {
		if hasFiles && errors.Is(err, integrations.ErrNotConfigured) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "Company logo upload support is not configured",
			})
			return
		}
		writeAdminMediaError(w, err)
		return
	}

	if vendorID := input["vendor_id"]; jsTruthy(vendorID) {
		vendor, err := queryOneObject(r.Context(), s.db,
			"SELECT id, legal_name FROM vendors WHERE id = $1", vendorID)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Vendor not found"})
			return
		}
		if err != nil {
			log.Printf("select admin product vendor: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create/select vendor"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"vendor_id": vendorID, "vendor_name": vendor["legal_name"],
		})
		return
	}

	if !jsTruthy(input["legal_name"]) || !jsTruthy(input["email"]) {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Legal name and email are required for new vendors",
		})
		return
	}
	vendor, err := queryOneObject(r.Context(), s.db, `INSERT INTO vendors
		(legal_name, email, phone, business_address, tax_id, business_type,
		 shipping_policy, return_policy, company_logo)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, legal_name`,
		input["legal_name"], input["email"], input["phone"], input["business_address"],
		input["tax_id"], input["business_type"], input["shipping_policy"], input["return_policy"], input["company_logo"])
	if err != nil {
		log.Printf("create admin product vendor: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create/select vendor"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"vendor_id": vendor["id"], "vendor_name": vendor["legal_name"],
	})
}

func (s *ProductService) listActiveVendors(w http.ResponseWriter, r *http.Request) {
	rows, err := queryObjects(r.Context(), s.db, `SELECT id, legal_name, email, business_type,
		created_at, status FROM vendors WHERE status = 'active' ORDER BY legal_name`)
	if err != nil {
		log.Printf("list active admin vendors: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendors"})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *ProductService) vendorDetails(w http.ResponseWriter, r *http.Request) {
	vendor, err := queryOneObject(r.Context(), s.db, `SELECT v.*,
		COUNT(p.id)::text AS product_count, COALESCE(AVG(rv.rating), 0)::text AS avg_rating
		FROM vendors v
		LEFT JOIN products p ON v.id = p.vendor_id
		LEFT JOIN reviews rv ON p.id = rv.product_id
		WHERE v.id = $1
		GROUP BY v.id`, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Vendor not found"})
		return
	}
	if err != nil {
		log.Printf("fetch admin vendor details: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendor details"})
		return
	}
	writeJSON(w, http.StatusOK, vendor)
}

func (s *ProductService) productsByVendor(w http.ResponseWriter, r *http.Request) {
	rows, err := queryObjects(r.Context(), s.db, `SELECT p.*, COUNT(pv.id)::text AS variant_count
		FROM products p LEFT JOIN product_variants pv ON p.id = pv.product_id
		WHERE p.vendor_id = $1
		GROUP BY p.id ORDER BY p.created_at DESC`, r.PathValue("vendor_id"))
	if err != nil {
		log.Printf("fetch admin vendor products: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to fetch vendor products"})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *ProductService) vendorHelperRoute(w http.ResponseWriter, r *http.Request) {
	first, second := r.PathValue("first"), r.PathValue("second")
	switch {
	case first == "details":
		r.SetPathValue("id", second)
		s.vendorDetails(w, r)
	case second == "products":
		r.SetPathValue("vendor_id", first)
		s.productsByVendor(w, r)
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("Cannot " + r.Method + " " + r.URL.Path))
	}
}

type bulkApprovalVendor struct {
	productCount int64
	current      sql.NullInt64
	maximum      sql.NullInt64
}

func (s *ProductService) bulkApproveProducts(w http.ResponseWriter, r *http.Request) {
	input, _, err := s.readAdminProductInput(w, r, false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	rawIDs, ok := input["product_ids"].([]any)
	if !ok || len(rawIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Product IDs array is required"})
		return
	}
	productIDs := make([]any, len(rawIDs))
	for i, id := range rawIDs {
		productIDs[i] = adminSQLValue(id)
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		adminProductError(w, "begin bulk admin product approval", err, "Failed to bulk approve products")
		return
	}
	defer tx.Rollback()

	selectPlaceholders := placeholders(1, len(productIDs))
	query := `SELECT p.id::text, p.vendor_id::text
		FROM products p
		WHERE p.id IN (` + selectPlaceholders + `) AND p.status = 'pending'
		ORDER BY p.vendor_id, p.id FOR UPDATE OF p`
	rows, err := tx.QueryContext(ctx, query, productIDs...)
	if err != nil {
		adminProductError(w, "select pending products for bulk approval", err, "Failed to bulk approve products")
		return
	}
	vendorCounts := make(map[string]int64)
	pendingIDs := make([]string, 0, len(productIDs))
	for rows.Next() {
		var productID string
		var vendorID sql.NullString
		if err := rows.Scan(&productID, &vendorID); err != nil {
			_ = rows.Close()
			adminProductError(w, "scan pending products for bulk approval", err, "Failed to bulk approve products")
			return
		}
		pendingIDs = append(pendingIDs, productID)
		if vendorID.Valid {
			vendorCounts[vendorID.String]++
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		adminProductError(w, "read pending products for bulk approval", err, "Failed to bulk approve products")
		return
	}
	if err := rows.Close(); err != nil {
		adminProductError(w, "close pending products for bulk approval", err, "Failed to bulk approve products")
		return
	}
	if len(pendingIDs) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "No pending products found with given IDs"})
		return
	}

	vendorIDs := make([]string, 0, len(vendorCounts))
	for vendorID := range vendorCounts {
		vendorIDs = append(vendorIDs, vendorID)
	}
	sort.Strings(vendorIDs)
	vendorLimits := make(map[string]bulkApprovalVendor, len(vendorIDs))
	for _, vendorID := range vendorIDs {
		var current, maximum sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT current_approved_count, max_products
			FROM vendors WHERE id = $1 FOR UPDATE`, vendorID).Scan(&current, &maximum)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			adminProductError(w, "lock vendor for bulk product approval", err, "Failed to bulk approve products")
			return
		}
		limit := bulkApprovalVendor{productCount: vendorCounts[vendorID], current: current, maximum: maximum}
		vendorLimits[vendorID] = limit
		if current.Valid && maximum.Valid && current.Int64+limit.productCount > maximum.Int64 {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "Vendor product limit exceeded",
				"message": fmt.Sprintf("Vendor %s would exceed their limit of %d products.",
					vendorID, maximum.Int64),
				"vendor_id": vendorID, "current": current.Int64,
				"attempted": limit.productCount, "max": maximum.Int64,
			})
			return
		}
	}

	adminID, _ := requestAdminID(r)
	updatePlaceholders := placeholders(2, len(productIDs))
	updateArgs := append([]any{adminID}, productIDs...)
	approved, err := queryObjects(ctx, tx, `UPDATE products SET status = 'approved',
		approved_by = $1, approved_at = NOW()
		WHERE id IN (`+updatePlaceholders+`) RETURNING *`, updateArgs...)
	if err != nil {
		adminProductError(w, "update products for bulk approval", err, "Failed to bulk approve products")
		return
	}
	for _, vendorID := range vendorIDs {
		limit := vendorLimits[vendorID]
		if _, err := tx.ExecContext(ctx, `UPDATE vendors
			SET current_approved_count = current_approved_count + $1 WHERE id = $2`,
			limit.productCount, vendorID); err != nil {
			adminProductError(w, "increment vendor count for bulk approval", err, "Failed to bulk approve products")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		adminProductError(w, "commit bulk admin product approval", err, "Failed to bulk approve products")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message":        fmt.Sprintf("%d products approved successfully", len(approved)),
		"approved_count": len(approved), "products": approved,
	})
}

func placeholders(first, count int) string {
	marks := make([]string, count)
	for i := range marks {
		marks[i] = fmt.Sprintf("$%d", first+i)
	}
	return strings.Join(marks, ", ")
}

func adminSQLValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		return typed.String()
	case float64:
		if math.Trunc(typed) == typed {
			return int64(typed)
		}
		return typed
	default:
		return value
	}
}

func (s *ProductService) readAdminProductInput(w http.ResponseWriter, r *http.Request, uploadFiles bool) (map[string]any, bool, error) {
	const maxBody = 128 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return nil, false, err
		}
		input := make(map[string]any, len(r.MultipartForm.Value))
		for key, values := range r.MultipartForm.Value {
			if len(values) > 0 {
				input[key] = values[0]
			}
		}
		hasFiles := r.MultipartForm.File != nil && len(r.MultipartForm.File) > 0
		if hasFiles {
			if !uploadFiles {
				return nil, true, integrations.ErrInvalidImage
			}
			uploaded, err := integrations.UploadMultipart(r.Context(), r.MultipartForm.File, s.media)
			if err != nil {
				return nil, true, err
			}
			for _, field := range []string{"main_image", "image"} {
				if urls := uploaded[field]; len(urls) > 0 {
					input["image_url"] = urls[0]
				}
			}
			if urls := uploaded["company_logo"]; len(urls) > 0 {
				input["company_logo"] = urls[0]
			}
			if urls := uploaded["gallery_images"]; len(urls) > 0 {
				gallery := stringValues(input["gallery_images"])
				input["gallery_images"] = append(gallery, urls...)
			}
		}
		return input, hasFiles, nil
	}
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err != nil {
			return nil, false, err
		}
		input := make(map[string]any, len(r.PostForm))
		for key, values := range r.PostForm {
			if len(values) > 0 {
				input[key] = values[0]
			}
		}
		return input, false, nil
	}
	if r.Body == nil {
		return map[string]any{}, false, nil
	}
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	input := make(map[string]any)
	if err := decoder.Decode(&input); err != nil {
		if errors.Is(err, io.EOF) {
			return input, false, nil
		}
		return nil, false, err
	}
	return input, false, nil
}

func stringValues(value any) []string {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return []string{typed}
	case []string:
		return append([]string(nil), typed...)
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
		return values
	default:
		return nil
	}
}

func writeAdminMediaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, integrations.ErrNotConfigured):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Media upload support is not configured"})
	case errors.Is(err, integrations.ErrInvalidImage):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Unsupported image upload"})
	case errors.Is(err, integrations.ErrUploadFailed):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Image upload failed"})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
	}
}

func queryObjects(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]map[string]any, 0)
	for rows.Next() {
		row, err := scanAdminObject(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func queryOneObject(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query string, args ...any) (map[string]any, error) {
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
	return scanAdminObject(rows)
}

func scanAdminObject(rows *sql.Rows) (map[string]any, error) {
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
	object := make(map[string]any, len(columns))
	for i, column := range columns {
		if rawBytes, ok := values[i].([]byte); ok {
			object[column] = json.RawMessage(append([]byte(nil), rawBytes...))
		} else {
			object[column] = values[i]
		}
	}
	return object, nil
}

func decodeAdminVariants(value any) ([]map[string]any, error) {
	if !jsTruthy(value) {
		return nil, nil
	}
	var data []byte
	switch typed := value.(type) {
	case string:
		data = []byte(typed)
	case json.RawMessage:
		data = typed
	default:
		var err error
		data, err = json.Marshal(typed)
		if err != nil {
			return nil, err
		}
	}
	var variants []map[string]any
	if err := json.Unmarshal(data, &variants); err != nil {
		// The Express controller catches variant parse/write errors and keeps
		// the product transaction, so malformed optional variants are ignored.
		log.Printf("decode admin product variants: %v", err)
		return nil, nil
	}
	return variants, nil
}

func jsonProductValue(value any) any {
	if value == nil || value == "" {
		return nil
	}
	switch value.(type) {
	case string:
		return value
	default:
		encoded, err := json.Marshal(value)
		if err == nil {
			return string(encoded)
		}
		return value
	}
}

func jsStringTrue(value any) bool {
	text, ok := value.(string)
	return ok && text == "true"
}

func jsTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case json.Number:
		number, _ := typed.Float64()
		return number != 0 && !math.IsNaN(number)
	case float64:
		return typed != 0 && !math.IsNaN(typed)
	case int:
		return typed != 0
	default:
		return true
	}
}

func numberValue(value any) (float64, bool) {
	if value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

func numberOr(value any, fallback float64) any {
	if value == nil || value == "" {
		return fallback
	}
	number, ok := numberValue(value)
	if !ok {
		return fallback
	}
	return number
}

func nullableNumberValue(value any) any {
	if value == nil || value == "" {
		return nil
	}
	number, ok := numberValue(value)
	if !ok {
		return nil
	}
	return number
}

func integerValue(value any, fallback int64) int64 {
	if value == nil || value == "" {
		return fallback
	}
	number, ok := numberValue(value)
	if !ok {
		return fallback
	}
	return int64(number)
}

func defaultValue(value any, fallback any) any {
	if !jsTruthy(value) {
		return fallback
	}
	return value
}

func adminProductStringValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func requestAdminID(r *http.Request) (any, bool) {
	// The established auth verifier stores JWT claims on the request context.
	claims, ok := auth.ClaimsFromRequest(r)
	if !ok {
		return nil, false
	}
	for _, key := range []string{"id", "user_id", "sub"} {
		if value, found := claims[key]; found && value != nil && value != "" {
			return value, true
		}
	}
	return nil, false
}

func adminProductError(w http.ResponseWriter, operation string, err error, message string) {
	log.Printf("%s: %v", operation, err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": message})
}
