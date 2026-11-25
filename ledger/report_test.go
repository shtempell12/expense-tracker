package ledger

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCache — кеш в памяти для тестов, считает обращения.
type fakeCache struct {
	mu   sync.Mutex
	data map[string][]byte
	ttl  map[string]time.Duration
	gets int
	hits int
}

func newFakeCache() *fakeCache {
	return &fakeCache{data: map[string][]byte{}, ttl: map[string]time.Duration{}}
}

func (c *fakeCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets++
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

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func seedReportData(t *testing.T) {
	t.Helper()
	mustSetBudget(t, Budget{Category: "еда", Limit: 5000})
	mustSetBudget(t, Budget{Category: "транспорт", Limit: 2000})
	mustSetBudget(t, Budget{Category: "кафе", Limit: 1000})

	for _, tx := range []Transaction{
		{Amount: 1000, Category: "еда", Date: day("2025-09-01")},
		{Amount: 1500, Category: "еда", Date: day("2025-09-15")},
		{Amount: 500, Category: "транспорт", Date: day("2025-09-30")},
		{Amount: 700, Category: "одежда", Date: day("2025-09-10")},
		{Amount: 999, Category: "еда", Date: day("2025-10-01")}, // вне периода
	} {
		if _, err := AddTransaction(tx); err != nil {
			t.Fatalf("AddTransaction: %v", err)
		}
	}
}

func TestGetReportSummary(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	seedReportData(t)

	rep, err := GetReportSummary(context.Background(), "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatalf("GetReportSummary: %v", err)
	}

	if rep.Total != 3700 {
		t.Errorf("Total = %v, want 3700", rep.Total)
	}
	want := []CategoryReport{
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
	Reset()
	t.Cleanup(Reset)

	tests := []struct{ name, from, to string }{
		{"bad from", "01.09.2025", "2025-09-30"},
		{"bad to", "2025-09-01", "2025-13-01"},
		{"from after to", "2025-10-01", "2025-09-01"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GetReportSummary(context.Background(), tt.from, tt.to)
			if !errors.Is(err, ErrInvalidPeriod) {
				t.Errorf("error = %v, want %v", err, ErrInvalidPeriod)
			}
		})
	}
}

func TestReportCache(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	seedReportData(t)

	fc := newFakeCache()
	cache = fc
	ctx := context.Background()

	first, err := GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if first.FromCache {
		t.Error("first call: expected cache miss")
	}
	if ttl := fc.ttl["report:summary:2025-09-01:2025-09-30"]; ttl != reportTTL {
		t.Errorf("ttl = %v, want %v", ttl, reportTTL)
	}

	second, err := GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if !second.FromCache {
		t.Error("second call: expected cache hit")
	}
	if second.Total != first.Total || len(second.Categories) != len(first.Categories) {
		t.Errorf("cached report differs: %+v vs %+v", second, first)
	}

	// новая транзакция сбрасывает кеш отчётов
	if _, err := AddTransaction(Transaction{Amount: 300, Category: "одежда", Date: day("2025-09-20")}); err != nil {
		t.Fatal(err)
	}
	third, err := GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if third.FromCache {
		t.Error("after AddTransaction: expected cache miss")
	}
	if third.Total != first.Total+300 {
		t.Errorf("Total = %v, want %v", third.Total, first.Total+300)
	}
}

func TestListBudgetsCache(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	fc := newFakeCache()
	cache = fc

	mustSetBudget(t, Budget{Category: "еда", Limit: 100})
	mustListBudgets(t) // miss → set
	mustListBudgets(t) // hit
	if fc.hits != 1 {
		t.Errorf("hits = %d, want 1", fc.hits)
	}

	// SetBudget удаляет budgets:all — следующее чтение видит новый лимит
	mustSetBudget(t, Budget{Category: "еда", Limit: 200})
	if got := mustListBudgets(t); len(got) != 1 || got[0].Limit != 200 {
		t.Errorf("budgets = %+v, want limit 200", got)
	}
}
