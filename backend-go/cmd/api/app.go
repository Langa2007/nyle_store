package main

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/langa2007/nyle_store/backend-go/internal/admin"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/commerce"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
	"github.com/langa2007/nyle_store/backend-go/internal/locations"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
	"github.com/langa2007/nyle_store/backend-go/internal/publiccontent"
	vendorflow "github.com/langa2007/nyle_store/backend-go/internal/vendor"
)

func newAPIServices(
	cfg config.Config,
	db *sql.DB,
	deliverySender auth.EmailSender,
	mediaUploader integrations.MediaUploader,
) ([]platform.RouteRegistrar, *auth.Service, error) {
	routeLimiters := platform.NewRouteLimiters(cfg.PublicAPIRateLimitMax)
	authService, err := auth.NewService(db, cfg, auth.Limiters{
		Auth: func(next http.Handler) http.Handler {
			return routeLimiters.Auth.Middleware(next)
		},
		OTP: func(next http.Handler) http.Handler {
			return routeLimiters.OTPSend.Middleware(next)
		},
		PasswordReset: func(next http.Handler) http.Handler {
			return routeLimiters.PasswordReset.Middleware(next)
		},
	}, deliverySender)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize authentication: %w", err)
	}

	commerceService, err := commerce.NewServiceWithLimiters(db, commerce.ServiceLimiters{
		CartMutation: routeLimiters.CartMutation.Middleware,
		Search:       routeLimiters.Search.Middleware,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize customer commerce: %w", err)
	}
	orderService, err := commerce.NewOrderService(
		db,
		authService.UserAuth,
		authService.VerifyAdmin,
		routeLimiters.OrderCreation.Middleware,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize customer orders: %w", err)
	}
	adminNotifications, err := admin.NewNotificationService(db, authService.VerifyAdmin)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize admin notifications: %w", err)
	}
	adminOperations, err := admin.NewOperationsService(db, authService.VerifyAdmin, admin.OperationLimiters{
		Search:     routeLimiters.Search.Middleware,
		AdminWrite: routeLimiters.AdminAction.Middleware,
	}, mediaUploader)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize admin operations: %w", err)
	}
	adminProducts, err := admin.NewProductService(db, authService.VerifyAdmin, admin.ProductLimiters{
		Action: routeLimiters.AdminAction.Middleware,
		Search: routeLimiters.Search.Middleware,
	}, admin.ProductIntegrations{
		Media: mediaUploader, Email: deliverySender,
		FrontendURL: cfg.FrontendURL, EmailFrom: cfg.ResendFromEmail,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize admin product operations: %w", err)
	}
	publicContentService, err := publiccontent.NewService(db, deliverySender, publiccontent.RouteOptions{
		UserAuth:    authService.UserAuth,
		VerifyAdmin: authService.VerifyAdmin,
		AdminEmail:  cfg.AdminEmail,
		Limiters: publiccontent.Limiters{
			Newsletter:  routeLimiters.Newsletter.Middleware,
			AdminAction: routeLimiters.AdminAction.Middleware,
			Search:      routeLimiters.Search.Middleware,
			Contact:     routeLimiters.Contact.Middleware,
			Report:      routeLimiters.Report.Middleware,
		},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize public content routes: %w", err)
	}
	locationService, err := locations.NewService(db, authService.LocationAuth)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize customer locations: %w", err)
	}
	vendorService, err := vendorflow.NewService(db, authService.VendorAuth, vendorflow.Limiters{
		AdminAuth: authService.VerifyAdmin,
		Apply:     routeLimiters.VendorApply.Middleware,
		Mutation:  routeLimiters.VendorMutation.Middleware,
		Search:    routeLimiters.Search.Middleware,
	}, mediaUploader)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize vendor workflows: %w", err)
	}
	vendorApprovalService, err := vendorflow.NewApprovalService(
		db,
		authService.VerifyAdmin,
		vendorflow.ApprovalLimiters{
			Search:     routeLimiters.Search.Middleware,
			AdminWrite: routeLimiters.AdminAction.Middleware,
		},
		deliverySender,
		cfg.FrontendURL,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize vendor approval routes: %w", err)
	}
	vendorLeadService, err := vendorflow.NewLeadService(
		db,
		authService.VerifyAdmin,
		deliverySender,
		cfg.SellerFrontendURL,
		cfg.ResendFromEmail,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize vendor lead routes: %w", err)
	}
	partnerService, err := vendorflow.NewPartnerService(
		db,
		authService.VerifyAdmin,
		deliverySender,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("initialize partner application routes: %w", err)
	}

	return []platform.RouteRegistrar{
		authService,
		commerceService,
		orderService,
		adminNotifications,
		adminOperations,
		adminProducts,
		publicContentService,
		locationService,
		vendorService,
		vendorApprovalService,
		vendorLeadService,
		partnerService,
	}, authService, nil
}
