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

	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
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

	server := &http.Server{
		Addr:              net.JoinHostPort("", cfg.Port),
		Handler:           platform.NewHandler(cfg),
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
