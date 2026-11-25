package ledger

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Store — то, что Ledger требует от хранилища. Основная реализация —
// PostgreSQL (postgres.go), в памяти — для тестов.
type Store interface {
	UpsertBudget(ctx context.Context, b Budget) error
	GetBudget(ctx context.Context, category string) (Budget, bool, error)
	ListBudgets(ctx context.Context) ([]Budget, error)

	InsertTransaction(ctx context.Context, tx Transaction) (int, error)
	ListTransactions(ctx context.Context) ([]Transaction, error)
	SpentByCategory(ctx context.Context, category string) (float64, error)

	// SpentByCategoryInPeriod — сумма трат по категориям за [from, to].
	SpentByCategoryInPeriod(ctx context.Context, from, to time.Time) (map[string]float64, error)
}

var (
	store Store = newMemoryStore()
	cache Cache // nil — кеш выключен
)

// Reset переключает Ledger на пустое хранилище в памяти без кеша.
// Нужна для изоляции тестов.
func Reset() {
	store = newMemoryStore()
	cache = nil
}

type memoryStore struct {
	mu           sync.Mutex
	transactions []Transaction
	budgets      map[string]Budget
}

func newMemoryStore() *memoryStore {
	return &memoryStore{budgets: map[string]Budget{}}
}

func (m *memoryStore) UpsertBudget(_ context.Context, b Budget) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.budgets[b.Category] = b
	return nil
}

func (m *memoryStore) GetBudget(_ context.Context, category string) (Budget, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.budgets[category]
	return b, ok, nil
}

func (m *memoryStore) ListBudgets(_ context.Context) ([]Budget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Budget, 0, len(m.budgets))
	for _, b := range m.budgets {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out, nil
}

func (m *memoryStore) InsertTransaction(_ context.Context, tx Transaction) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tx.ID = len(m.transactions) + 1
	m.transactions = append(m.transactions, tx)
	return tx.ID, nil
}

func (m *memoryStore) ListTransactions(_ context.Context) ([]Transaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Transaction, len(m.transactions))
	copy(out, m.transactions)
	// как в postgres: ORDER BY date DESC, id DESC
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (m *memoryStore) SpentByCategory(_ context.Context, category string) (float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum float64
	for _, t := range m.transactions {
		if t.Category == category {
			sum += t.Amount
		}
	}
	return sum, nil
}

func (m *memoryStore) SpentByCategoryInPeriod(_ context.Context, from, to time.Time) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]float64{}
	for _, t := range m.transactions {
		d := truncateDay(t.Date)
		if d.Before(from) || d.After(to) {
			continue
		}
		out[t.Category] += t.Amount
	}
	return out, nil
}

func truncateDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
