package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
	"github.com/shtempell12/expense-tracker/ledger/internal/repository/memory"
)

var ctx = context.Background()

func newTestService(cache Cache) Service {
	return New(memory.NewBudgetRepo(), memory.NewExpenseRepo(), cache)
}

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestAddTransactionBudget(t *testing.T) {
	s := newTestService(nil)
	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 5000})

	t.Run("within limit", func(t *testing.T) {
		tx, err := s.AddTransaction(ctx, domain.Transaction{Amount: 4000, Category: "еда", Date: day("2025-09-10")})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tx.ID != 1 {
			t.Errorf("ID = %d, want 1", tx.ID)
		}
	})

	t.Run("exactly limit", func(t *testing.T) {
		if _, err := s.AddTransaction(ctx, domain.Transaction{Amount: 1000, Category: "еда", Date: day("2025-09-10")}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("exceeded", func(t *testing.T) {
		before := countTransactions(t, s)
		_, err := s.AddTransaction(ctx, domain.Transaction{Amount: 0.01, Category: "еда", Date: day("2025-09-10")})
		if !errors.Is(err, domain.ErrBudgetExceeded) {
			t.Fatalf("error = %v, want %v", err, domain.ErrBudgetExceeded)
		}
		if after := countTransactions(t, s); after != before {
			t.Errorf("transactions count changed: %d -> %d", before, after)
		}
	})

	t.Run("no budget for category", func(t *testing.T) {
		if _, err := s.AddTransaction(ctx, domain.Transaction{Amount: 100000, Category: "одежда", Date: day("2025-09-10")}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid transaction is not saved", func(t *testing.T) {
		before := countTransactions(t, s)
		_, err := s.AddTransaction(ctx, domain.Transaction{Amount: -5, Category: "еда", Date: day("2025-09-10")})
		if !errors.Is(err, domain.ErrInvalidAmount) {
			t.Fatalf("error = %v, want %v", err, domain.ErrInvalidAmount)
		}
		if after := countTransactions(t, s); after != before {
			t.Errorf("transactions count changed: %d -> %d", before, after)
		}
	})
}

func TestSetBudget(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)

	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 1000})
	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 3000})
	mustSetBudget(t, s, domain.Budget{Category: "кафе", Limit: 500})

	list := mustListBudgets(t, s)
	if len(list) != 2 || list[0] != (domain.Budget{Category: "еда", Limit: 3000}) {
		t.Fatalf("budgets = %+v", list)
	}

	if _, err := s.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 0}); !errors.Is(err, domain.ErrInvalidLimit) {
		t.Errorf("SetBudget(limit 0) error = %v, want %v", err, domain.ErrInvalidLimit)
	}
	if got := mustListBudgets(t, s)[0].Limit; got != 3000 {
		t.Errorf("invalid budget overwrote limit: %v", got)
	}
}

func TestListTransactionsOrder(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)

	for _, d := range []string{"2025-09-10", "2025-09-12", "2025-09-11"} {
		if _, err := s.AddTransaction(ctx, domain.Transaction{Amount: 1, Category: "еда", Date: day(d)}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListTransactions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := []int{list[0].ID, list[1].ID, list[2].ID}
	if got[0] != 2 || got[1] != 3 || got[2] != 1 {
		t.Errorf("order by date desc: ids = %v, want [2 3 1]", got)
	}
}

func TestLoadBudgets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		wantErr   string
		wantCount int
	}{
		{"ok", `[{"category":"еда","limit":5000},{"category":"кафе","limit":2000}]`, "", 2},
		{"empty array", `[]`, "", 0},
		{"broken json", `[{"category":`, "parse budgets json", 0},
		{"not an array", `{"category":"еда","limit":1}`, "parse budgets json", 0},
		{"invalid budget", `[{"category":"еда","limit":-1}]`, "budget #1", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestService(nil)

			err := LoadBudgets(ctx, s, strings.NewReader(tt.input))
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
			if got := len(mustListBudgets(t, s)); got != tt.wantCount {
				t.Errorf("budgets count = %d, want %d", got, tt.wantCount)
			}
		})
	}
}

// --- отчёт и кеш ---

type fakeCache struct {
	mu   sync.Mutex
	data map[string][]byte
	ttl  map[string]time.Duration
	hits int
}

func newFakeCache() *fakeCache {
	return &fakeCache{data: map[string][]byte{}, ttl: map[string]time.Duration{}}
}

func (c *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[key]
	if ok {
		c.hits++
	}
	return v, ok, nil
}

func (c *fakeCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[key] = val
	c.ttl[key] = ttl
	return nil
}

func (c *fakeCache) Delete(_ context.Context, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range keys {
		delete(c.data, k)
	}
	return nil
}

func (c *fakeCache) DeletePrefix(_ context.Context, prefix string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.data {
		if strings.HasPrefix(k, prefix) {
			delete(c.data, k)
		}
	}
	return nil
}

func seedReportData(t *testing.T, s Service) {
	t.Helper()
	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 5000})
	mustSetBudget(t, s, domain.Budget{Category: "транспорт", Limit: 2000})
	mustSetBudget(t, s, domain.Budget{Category: "кафе", Limit: 1000})

	for _, tx := range []domain.Transaction{
		{Amount: 1000, Category: "еда", Date: day("2025-09-01")},
		{Amount: 1500, Category: "еда", Date: day("2025-09-15")},
		{Amount: 500, Category: "транспорт", Date: day("2025-09-30")},
		{Amount: 700, Category: "одежда", Date: day("2025-09-10")},
		{Amount: 999, Category: "еда", Date: day("2025-10-01")}, // вне периода
	} {
		if _, err := s.AddTransaction(ctx, tx); err != nil {
			t.Fatalf("AddTransaction: %v", err)
		}
	}
}

func TestGetReportSummary(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)
	seedReportData(t, s)

	rep, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 3700 {
		t.Errorf("Total = %v, want 3700", rep.Total)
	}
	want := []domain.CategoryReport{
		{Category: "еда", Spent: 2500, Limit: 5000, Percent: 50},
		{Category: "одежда", Spent: 700},
		{Category: "транспорт", Spent: 500, Limit: 2000, Percent: 25},
		{Category: "кафе", Spent: 0, Limit: 1000, Percent: 0},
	}
	if len(rep.Categories) != len(want) {
		t.Fatalf("categories = %+v, want %+v", rep.Categories, want)
	}
	for i := range want {
		if rep.Categories[i] != want[i] {
			t.Errorf("categories[%d] = %+v, want %+v", i, rep.Categories[i], want[i])
		}
	}
}

func TestGetReportSummaryInvalidPeriod(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)

	tests := []struct{ name, from, to string }{
		{"bad from", "01.09.2025", "2025-09-30"},
		{"bad to", "2025-09-01", "2025-13-01"},
		{"from after to", "2025-10-01", "2025-09-01"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := s.GetReportSummary(ctx, tt.from, tt.to)
			if !errors.Is(err, domain.ErrInvalidPeriod) {
				t.Errorf("error = %v, want %v", err, domain.ErrInvalidPeriod)
			}
		})
	}
}

func TestReportCache(t *testing.T) {
	t.Parallel()
	fc := newFakeCache()
	s := newTestService(fc)
	seedReportData(t, s)

	first, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if first.FromCache {
		t.Error("first call: expected cache miss")
	}
	if ttl := fc.ttl["report:summary:2025-09-01:2025-09-30"]; ttl != reportTTL {
		t.Errorf("ttl = %v, want %v", ttl, reportTTL)
	}

	second, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if !second.FromCache || second.Total != first.Total || len(second.Categories) != len(first.Categories) {
		t.Errorf("second call: want same report from cache, got %+v", second)
	}

	// новая транзакция сбрасывает кеш отчётов
	if _, err := s.AddTransaction(ctx, domain.Transaction{Amount: 300, Category: "одежда", Date: day("2025-09-20")}); err != nil {
		t.Fatal(err)
	}
	third, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if third.FromCache || third.Total != first.Total+300 {
		t.Errorf("after AddTransaction: FromCache=%v Total=%v", third.FromCache, third.Total)
	}
}

func TestListBudgetsCache(t *testing.T) {
	t.Parallel()
	fc := newFakeCache()
	s := newTestService(fc)

	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 100})
	mustListBudgets(t, s) // miss → set
	mustListBudgets(t, s) // hit
	if fc.hits != 1 {
		t.Errorf("hits = %d, want 1", fc.hits)
	}

	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 200})
	if got := mustListBudgets(t, s); len(got) != 1 || got[0].Limit != 200 {
		t.Errorf("budgets = %+v, want limit 200", got)
	}
}

func mustSetBudget(t *testing.T, s Service, b domain.Budget) {
	t.Helper()
	if _, err := s.SetBudget(ctx, b); err != nil {
		t.Fatalf("SetBudget(%+v): %v", b, err)
	}
}

func mustListBudgets(t *testing.T, s Service) []domain.Budget {
	t.Helper()
	list, err := s.ListBudgets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func countTransactions(t *testing.T, s Service) int {
	t.Helper()
	list, err := s.ListTransactions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}
