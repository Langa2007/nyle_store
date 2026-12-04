package auth

import (
	"context"
	"database/sql"
	"fmt"
)

func EnsureSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth schema migration: %w", err)
	}
	defer tx.Rollback()

	statements := []string{
		`ALTER TABLE users
			ADD COLUMN IF NOT EXISTS refresh_token TEXT,
			ADD COLUMN IF NOT EXISTS last_ip VARCHAR(45),
			ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP,
			ADD COLUMN IF NOT EXISTS phone VARCHAR(50),
			ADD COLUMN IF NOT EXISTS cookie_preferences JSONB`,
		`ALTER TABLE vendors
			ADD COLUMN IF NOT EXISTS login_otp VARCHAR(255),
			ADD COLUMN IF NOT EXISTS login_otp_expires TIMESTAMP,
			ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP`,
		`CREATE TABLE IF NOT EXISTS password_reset_tokens (
			id SERIAL PRIMARY KEY,
			token VARCHAR(128) NOT NULL,
			expires_at BIGINT NOT NULL,
			created_at TIMESTAMP DEFAULT NOW(),
			user_id VARCHAR(255) NOT NULL,
			user_type VARCHAR(20) NOT NULL CHECK (user_type IN ('user', 'vendor'))
		)`,
		`CREATE INDEX IF NOT EXISTS password_reset_tokens_lookup_idx
			ON password_reset_tokens (user_type, user_id, expires_at)`,
		`CREATE TABLE IF NOT EXISTS user_sessions (
			id SERIAL PRIMARY KEY,
			user_id VARCHAR(255) NOT NULL,
			session_token VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW(),
			expires_at TIMESTAMP NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS vendor_sessions (
			id SERIAL PRIMARY KEY,
			vendor_id INTEGER NOT NULL,
			session_token VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW(),
			expires_at TIMESTAMP NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply auth schema migration: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit auth schema migration: %w", err)
	}
	return nil
}
