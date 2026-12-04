package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load configuration: %v", err)
	}

	startupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	db, err := platform.OpenDatabase(startupCtx, cfg.DatabaseURL)
	cancel()
	if err != nil {
		log.Fatalf("initialize PostgreSQL: %v", err)
	}
	defer db.Close()
	emailSender := auth.ResendSender{
		APIKey: cfg.ResendAPIKey,
		Client: &http.Client{Timeout: 10 * time.Second},
	}
	emailQueue, err := integrations.NewEmailQueueService(cfg.RedisURL, emailSender, cfg.ResendFromEmail)
	if err != nil {
		log.Fatalf("initialize Redis email queue: %v", err)
	}
	defer func() {
		if err := emailQueue.Close(); err != nil {
			log.Printf("close Redis email queue: %v", err)
		}
	}()
	var deliverySender auth.EmailSender = emailQueue
	if cfg.ResendAPIKey == "" {
		// Preserve the provider's explicit missing-configuration error instead
		// of accepting jobs that the worker cannot deliver.
		deliverySender = emailSender
	}
	mediaUploader := integrations.CloudinaryUploader{
		CloudName: cfg.CloudinaryCloudName,
		APIKey:    cfg.CloudinaryAPIKey,
		APISecret: cfg.CloudinaryAPISecret,
		Client:    &http.Client{Timeout: 30 * time.Second},
	}

	migrationCtx, cancelMigration := context.WithTimeout(context.Background(), 20*time.Second)
	if err := auth.EnsureSchema(migrationCtx, db); err != nil {
		cancelMigration()
		log.Fatalf("initialize authentication schema: %v", err)
	}
	if err := publiccontent.EnsureSchema(migrationCtx, db); err != nil {
		cancelMigration()
		log.Fatalf("initialize public content schema: %v", err)
	}
	cancelMigration()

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
		log.Fatalf("initialize authentication: %v", err)
	}
	emailQueue.SetAdminAuthorization(authService.VerifyAdmin)
	queueCtx, cancelQueue := context.WithCancel(context.Background())
	defer cancelQueue()
	emailQueue.Start(queueCtx)
	commerceService, err := commerce.NewServiceWithLimiters(db, commerce.ServiceLimiters{
		CartMutation: routeLimiters.CartMutation.Middleware,
		Search:       routeLimiters.Search.Middleware,
	})
	if err != nil {
		log.Fatalf("initialize customer commerce: %v", err)
	}
	orderService, err := commerce.NewOrderService(
		db,
		authService.UserAuth,
		authService.VerifyAdmin,
		routeLimiters.OrderCreation.Middleware,
	)
	if err != nil {
		log.Fatalf("initialize customer orders: %v", err)
	}
	adminNotifications, err := admin.NewNotificationService(db, authService.VerifyAdmin)
	if err != nil {
		log.Fatalf("initialize admin notifications: %v", err)
	}
	adminOperations, err := admin.NewOperationsService(db, authService.VerifyAdmin, admin.OperationLimiters{
		Search:     routeLimiters.Search.Middleware,
		AdminWrite: routeLimiters.AdminAction.Middleware,
	}, mediaUploader)
	if err != nil {
		log.Fatalf("initialize admin operations: %v", err)
	}
	adminProducts, err := admin.NewProductService(db, authService.VerifyAdmin, admin.ProductLimiters{
		Action: routeLimiters.AdminAction.Middleware,
		Search: routeLimiters.Search.Middleware,
	}, admin.ProductIntegrations{
		Media: mediaUploader, Email: deliverySender,
		FrontendURL: cfg.FrontendURL, EmailFrom: cfg.ResendFromEmail,
	})
	if err != nil {
		log.Fatalf("initialize admin product operations: %v", err)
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
		log.Fatalf("initialize newsletter and hero routes: %v", err)
	}
	locationService, err := locations.NewService(db, authService.LocationAuth)
	if err != nil {
		log.Fatalf("initialize customer locations: %v", err)
	}
	vendorService, err := vendorflow.NewService(db, authService.VendorAuth, vendorflow.Limiters{
		AdminAuth: authService.VerifyAdmin,
		Apply:     routeLimiters.VendorApply.Middleware,
		Mutation:  routeLimiters.VendorMutation.Middleware,
		Search:    routeLimiters.Search.Middleware,
	}, mediaUploader)
	if err != nil {
		log.Fatalf("initialize vendor workflows: %v", err)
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
		log.Fatalf("initialize vendor approval routes: %v", err)
	}
	vendorLeadService, err := vendorflow.NewLeadService(
		db,
		authService.VerifyAdmin,
		deliverySender,
		cfg.SellerFrontendURL,
		cfg.ResendFromEmail,
	)
	if err != nil {
		log.Fatalf("initialize vendor lead routes: %v", err)
	}
	partnerService, err := vendorflow.NewPartnerService(
		db,
		authService.VerifyAdmin,
		deliverySender,
	)
	if err != nil {
		log.Fatalf("initialize partner application routes: %v", err)
	}

	server := &http.Server{
		Addr:              net.JoinHostPort("", cfg.Port),
		Handler:           platform.NewHandler(cfg, authService, commerceService, orderService, adminNotifications, adminOperations, adminProducts, publicContentService, locationService, vendorService, vendorApprovalService, vendorLeadService, partnerService, emailQueue),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("Go API listening on port %s", cfg.Port)
		serverErrors <- server.ListenAndServe()
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve HTTP: %v", err)
		}
	case signal := <-signals:
		log.Printf("received %s, shutting down", signal)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful HTTP shutdown failed: %v", err)
			if closeErr := server.Close(); closeErr != nil {
				log.Printf("force HTTP shutdown failed: %v", closeErr)
			}
		}
	}
}
