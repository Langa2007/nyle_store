package vendor

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
)

type Middleware func(http.Handler) http.Handler

type Limiters struct {
	AdminAuth Middleware
	Apply     Middleware
	Mutation  Middleware
	Search    Middleware
}

type Service struct {
	db         *sql.DB
	vendorAuth Middleware
	adminAuth  Middleware
	apply      Middleware
	mutation   Middleware
	search     Middleware
	media      integrations.MediaUploader
}

func NewService(db *sql.DB, vendorAuth Middleware, limiters Limiters, mediaUploaders ...integrations.MediaUploader) (*Service, error) {
	if db == nil {
		return nil, errors.New("vendor database is required")
	}
	if vendorAuth == nil {
		return nil, errors.New("vendor authentication middleware is required")
	}
	if limiters.AdminAuth == nil {
		return nil, errors.New("administrator authentication middleware is required")
	}
	var media integrations.MediaUploader
	if len(mediaUploaders) > 0 {
		media = mediaUploaders[0]
	}
	return &Service{
		db:         db,
		vendorAuth: vendorAuth,
		adminAuth:  limiters.AdminAuth,
		apply:      limiters.Apply,
		mutation:   limiters.Mutation,
		search:     limiters.Search,
		media:      media,
	}, nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/vendors/apply", s.withLimiter(s.apply, http.HandlerFunc(s.applyForVendor)))
	mux.Handle("POST /api/vendors/apply/{$}", s.withLimiter(s.apply, http.HandlerFunc(s.applyForVendor)))
	mux.Handle("GET /api/vendors/me", s.vendor(http.HandlerFunc(s.myProfile)))
	mux.Handle("GET /api/vendors", s.adminAuth(s.withLimiter(s.search, s.adminList())))
	mux.Handle("GET /api/vendors/{$}", s.adminAuth(s.withLimiter(s.search, s.adminList())))
	mux.Handle("POST /api/vendor/products", s.vendor(s.withLimiter(s.mutation, http.HandlerFunc(s.createProduct))))
	mux.Handle("POST /api/vendor/products/{$}", s.vendor(s.withLimiter(s.mutation, http.HandlerFunc(s.createProduct))))
	mux.Handle("GET /api/vendor/products", s.vendor(s.withLimiter(s.search, http.HandlerFunc(s.listProducts))))
	mux.Handle("GET /api/vendor/products/{$}", s.vendor(s.withLimiter(s.search, http.HandlerFunc(s.listProducts))))
	mux.Handle("PUT /api/vendor/products/{id}", s.vendor(s.withLimiter(s.mutation, http.HandlerFunc(s.updateProduct))))
	mux.Handle("DELETE /api/vendor/products/{id}", s.vendor(s.withLimiter(s.mutation, http.HandlerFunc(s.deleteProduct))))
	mux.Handle("GET /api/vendor/products/stats", s.vendor(http.HandlerFunc(s.productStats)))
	mux.Handle("POST /api/vendor/products/{id}/submit", s.vendor(s.withLimiter(s.mutation, http.HandlerFunc(s.submitForApproval))))
	mux.Handle("GET /api/vendor/products/drafts", s.vendor(http.HandlerFunc(s.listDrafts)))
	mux.Handle("GET /api/vendor/products/pending", s.vendor(http.HandlerFunc(s.listPending)))
}

func (s *Service) vendor(next http.Handler) http.Handler {
	return s.vendorAuth(next)
}

func (s *Service) withLimiter(middleware Middleware, next http.Handler) http.Handler {
	if middleware == nil {
		return next
	}
	return middleware(next)
}
