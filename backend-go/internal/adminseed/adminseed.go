package adminseed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

func Create(ctx context.Context, db *sql.DB, name, email, password string) (bool, error) {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	if err != nil {
		return false, fmt.Errorf("hash admin password: %w", err)
	}

	var existingID any
	err = db.QueryRowContext(ctx, "SELECT id FROM users WHERE email = $1 LIMIT 1", email).Scan(&existingID)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("check existing admin: %w", err)
	}

	_, err = db.ExecContext(
		ctx,
		"INSERT INTO users (name, email, password, is_admin) VALUES ($1, $2, $3, $4)",
		name,
		email,
		string(hashedPassword),
		true,
	)
	if err != nil {
		return false, fmt.Errorf("insert admin user: %w", err)
	}
	return true, nil
}
