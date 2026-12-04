package adminseed

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"
)

type bcryptPasswordMatcher struct {
	password string
}

func (matcher bcryptPasswordMatcher) Match(value driver.Value) bool {
	hash, ok := value.(string)
	if !ok {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(matcher.password)) == nil
}

func TestCreateAdminInsertsBcryptHashWhenEmailDoesNotExist(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT id FROM users WHERE email = \\$1 LIMIT 1").
		WithArgs("admin@example.test").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("INSERT INTO users \\(name, email, password, is_admin\\) VALUES \\(\\$1, \\$2, \\$3, \\$4\\)").
		WithArgs("Admin", "admin@example.test", bcryptPasswordMatcher{password: "test-password"}, true).
		WillReturnResult(sqlmock.NewResult(1, 1))

	created, err := Create(context.Background(), db, "Admin", "admin@example.test", "test-password")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if !created {
		t.Fatal("Create() = false, want true")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("SQL expectations: %v", err)
	}
}

func TestCreateAdminDoesNotChangeExistingUser(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT id FROM users WHERE email = \\$1 LIMIT 1").
		WithArgs("admin@example.test").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	created, err := Create(context.Background(), db, "Admin", "admin@example.test", "test-password")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created {
		t.Fatal("Create() = true, want false for an existing user")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("SQL expectations: %v", err)
	}
}
