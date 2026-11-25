package ledger

import (
	"context"
	"os"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/shtempell12/expense-tracker/ledger/internal/db"
)

// Интеграционный тест с настоящим PostgreSQL. Запускается, только если
// задан TEST_DATABASE_URL — база будет очищена:
//
//	TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable go test ./...
func TestPostgresStore(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	if err := goose.Up(conn, "migrations"); err != nil {
		t.Fatalf("goose up: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `TRUNCATE budgets, expenses RESTART IDENTITY`); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	Reset()
	UseDB(conn)
	t.Cleanup(Reset)

	t.Run("upsert budget", func(t *testing.T) {
		mustSetBudget(t, Budget{Category: "еда", Limit: 1000})
		mustSetBudget(t, Budget{Category: "еда", Limit: 5000})
		mustSetBudget(t, Budget{Category: "кафе", Limit: 300.5})

		list := mustListBudgets(t)
		if len(list) != 2 || list[0] != (Budget{Category: "еда", Limit: 5000}) || list[1].Limit != 300.5 {
			t.Errorf("budgets = %+v", list)
		}
	})

	t.Run("add and list transactions", func(t *testing.T) {
		tx, err := AddTransaction(Transaction{Amount: 450.25, Category: "еда", Description: "ланч", Date: day("2025-09-10")})
		if err != nil {
			t.Fatal(err)
		}
		if tx.ID == 0 {
			t.Error("ID was not set from RETURNING id")
		}
		if _, err := AddTransaction(Transaction{Amount: 100, Category: "еда", Date: day("2025-09-12")}); err != nil {
			t.Fatal(err)
		}

		list := mustListTransactions(t)
		if len(list) != 2 {
			t.Fatalf("len = %d, want 2", len(list))
		}
		// ORDER BY date DESC
		if !list[0].Date.Equal(day("2025-09-12")) || list[1].Description != "ланч" || list[1].Amount != 450.25 {
			t.Errorf("transactions = %+v", list)
		}
	})

	t.Run("budget exceeded is not inserted", func(t *testing.T) {
		before := countTransactions(t)
		_, err := AddTransaction(Transaction{Amount: 5000, Category: "еда", Date: day("2025-09-13")})
		assertErrorIs(t, err, ErrBudgetExceeded)
		if after := countTransactions(t); after != before {
			t.Errorf("count changed %d -> %d", before, after)
		}
	})

	t.Run("report", func(t *testing.T) {
		rep, err := GetReportSummary(ctx, "2025-09-01", "2025-09-30")
		if err != nil {
			t.Fatal(err)
		}
		if rep.Total != 550.25 {
			t.Errorf("Total = %v, want 550.25", rep.Total)
		}
		if rep.Categories[0].Category != "еда" || rep.Categories[0].Percent != 11.01 {
			t.Errorf("categories = %+v", rep.Categories)
		}
	})
}
