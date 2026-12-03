package pg

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/shtempell12/expense-tracker/auth/internal/domain"
	"github.com/shtempell12/expense-tracker/auth/migrations"
)

// Интеграционный тест: нужен TEST_DATABASE_URL (таблица users будет очищена).
func TestUserRepo(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	goose.SetBaseFS(migrations.FS)
	goose.SetTableName(migrations.TableName)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.Up(conn, "."); err != nil {
		t.Fatalf("goose up: %v", err)
	}
	if _, err := conn.Exec("TRUNCATE users RESTART IDENTITY"); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	r := NewUserRepo(conn)
	id, err := r.Create(ctx, domain.User{Email: "a@b.cd", PasswordHash: "hash"})
	if err != nil || id != 1 {
		t.Fatalf("Create = %d, %v", id, err)
	}
	if _, err := r.Create(ctx, domain.User{Email: "a@b.cd", PasswordHash: "x"}); !errors.Is(err, domain.ErrUserExists) {
		t.Errorf("duplicate: err = %v", err)
	}
	u, ok, err := r.GetByEmail(ctx, "a@b.cd")
	if err != nil || !ok || u.ID != 1 || u.PasswordHash != "hash" || u.CreatedAt.IsZero() {
		t.Errorf("GetByEmail = %+v, %v, %v", u, ok, err)
	}
	if _, ok, err := r.GetByEmail(ctx, "none@b.cd"); ok || err != nil {
		t.Errorf("missing: ok %v err %v", ok, err)
	}
}
