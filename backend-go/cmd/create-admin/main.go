package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/langa2007/nyle_store/backend-go/internal/adminseed"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
	"github.com/langa2007/nyle_store/backend-go/internal/platform"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	required := []string{"ADMIN_NAME", "ADMIN_EMAIL", "ADMIN_PASSWORD"}
	values := make([]string, len(required))
	missing := make([]string, 0)
	for i, key := range required {
		values[i] = os.Getenv(key)
		if strings.TrimSpace(values[i]) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := platform.OpenDatabase(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer db.Close()

	created, err := adminseed.Create(ctx, db, values[0], values[1], values[2])
	if err != nil {
		return err
	}
	if !created {
		log.Print("Admin user already exists")
		return nil
	}
	log.Print("Admin user created")
	return nil
}
