package pg

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/shtempell12/expense-tracker/ledger/internal/db"
	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

// Интеграционные тесты с настоящим PostgreSQL. Запускаются, только если
// задан TEST_DATABASE_URL — таблицы будут очищены.
func setupDB(t *testing.T) (*BudgetRepo, *ExpenseRepo) {
	t.Helper()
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

	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.Up(conn, "../../../migrations"); err != nil {
		t.Fatalf("goose up: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `TRUNCATE budgets, expenses RESTART IDENTITY`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return NewBudgetRepo(conn), NewExpenseRepo(conn)
}

func day(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

func TestBudgetRepo(t *testing.T) {
	budgets, _ := setupDB(t)
	ctx := context.Background()

	for _, b := range []domain.Budget{
		{Category: "еда", Limit: 1000},
		{Category: "еда", Limit: 5000}, // upsert
		{Category: "кафе", Limit: 300.5},
	} {
		if err := budgets.Upsert(ctx, b); err != nil {
			t.Fatalf("Upsert(%+v): %v", b, err)
		}
	}

	list, err := budgets.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Budget{{Category: "еда", Limit: 5000}, {Category: "кафе", Limit: 300.5}}
	if len(list) != 2 || list[0] != want[0] || list[1] != want[1] {
		t.Errorf("List() = %+v, want %+v", list, want)
	}

	b, ok, err := budgets.GetByCategory(ctx, "еда")
	if err != nil || !ok || b.Limit != 5000 {
		t.Errorf("GetByCategory(еда) = %+v, %v, %v", b, ok, err)
	}
	if _, ok, err := budgets.GetByCategory(ctx, "нет такой"); ok || err != nil {
		t.Errorf("GetByCategory(missing) = %v, %v", ok, err)
	}
}

func TestExpenseRepo(t *testing.T) {
	_, expenses := setupDB(t)
	ctx := context.Background()

	txs := []domain.Transaction{
		{Amount: 450.25, Category: "еда", Description: "ланч", Date: day("2025-09-10")},
		{Amount: 100, Category: "еда", Date: day("2025-09-12")},
		{Amount: 70, Category: "кафе", Date: day("2025-09-12")},
		{Amount: 999, Category: "еда", Date: day("2025-10-01")},
	}
	for i, tx := range txs {
		id, err := expenses.Add(ctx, tx)
		if err != nil {
			t.Fatal(err)
		}
		if id != i+1 {
			t.Errorf("id = %d, want %d", id, i+1)
		}
	}

	list, err := expenses.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 || list[0].ID != 4 || list[1].ID != 3 || list[3].Description != "ланч" || list[3].Amount != 450.25 {
		t.Errorf("List() order/content wrong: %+v", list)
	}

	sum, err := expenses.SumByCategory(ctx, "еда")
	if err != nil || sum != 1549.25 {
		t.Errorf("SumByCategory(еда) = %v, %v", sum, err)
	}
	if sum, _ := expenses.SumByCategory(ctx, "нет такой"); sum != 0 {
		t.Errorf("SumByCategory(missing) = %v", sum)
	}

	from, to := day("2025-09-01"), day("2025-09-30")
	cats, err := expenses.ListCategories(ctx, from, to)
	if err != nil || len(cats) != 2 || cats[0] != "еда" || cats[1] != "кафе" {
		t.Errorf("ListCategories = %v, %v", cats, err)
	}
	if sum, err := expenses.SumByCategoryInPeriod(ctx, "еда", from, to); err != nil || sum != 550.25 {
		t.Errorf("SumByCategoryInPeriod(еда) = %v, %v", sum, err)
	}
	if sum, _ := expenses.SumByCategoryInPeriod(ctx, "кафе", from, to); sum != 70 {
		t.Errorf("SumByCategoryInPeriod(кафе) = %v", sum)
	}

	// отменённый контекст прерывает SQL
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := expenses.SumByCategoryInPeriod(cctx, "еда", from, to); !errors.Is(err, context.Canceled) {
		t.Errorf("with cancelled ctx: err = %v, want context.Canceled", err)
	}
}
