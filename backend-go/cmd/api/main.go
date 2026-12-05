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

	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/integrations"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
	"github.com/langa2007/nyle_store/backend-go/internal/publiccontent"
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
	var (
		emailQueue     *integrations.EmailQueueService
		deliverySender auth.EmailSender = emailSender
	)
	if cfg.RedisURL != "" && cfg.ResendAPIKey != "" {
		emailQueue, err = integrations.NewEmailQueueService(cfg.RedisURL, emailSender, cfg.ResendFromEmail)
		if err != nil {
			log.Fatalf("initialize Redis email queue: %v", err)
		}
		defer func() {
			if err := emailQueue.Close(); err != nil {
				log.Printf("close Redis email queue: %v", err)
			}
		}()
		deliverySender = emailQueue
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

	apiServices, authService, err := newAPIServices(cfg, db, deliverySender, mediaUploader)
	if err != nil {
		log.Fatalf("initialize Go API routes: %v", err)
	}
	if emailQueue != nil {
		emailQueue.SetAdminAuthorization(authService.VerifyAdmin)
		queueCtx, cancelQueue := context.WithCancel(context.Background())
		defer cancelQueue()
		emailQueue.Start(queueCtx)
		apiServices = append(apiServices, emailQueue)
	}

	server := &http.Server{
		Addr:              net.JoinHostPort("", cfg.Port),
		Handler:           platform.NewHandler(cfg, apiServices...),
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
