// Package memory — репозитории в памяти. Используются в тестах и там,
// где база не нужна.
package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

type BudgetRepo struct {
	mu      sync.RWMutex
	budgets map[string]domain.Budget
}

var _ domain.BudgetRepository = (*BudgetRepo)(nil)

func NewBudgetRepo() *BudgetRepo {
	return &BudgetRepo{budgets: map[string]domain.Budget{}}
}

func (r *BudgetRepo) Upsert(_ context.Context, b domain.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.budgets[b.Category] = b
	return nil
}

func (r *BudgetRepo) GetByCategory(_ context.Context, category string) (domain.Budget, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.budgets[category]
	return b, ok, nil
}

func (r *BudgetRepo) List(_ context.Context) ([]domain.Budget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Budget, 0, len(r.budgets))
	for _, b := range r.budgets {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out, nil
}

type ExpenseRepo struct {
	mu  sync.RWMutex
	txs []domain.Transaction
}

var _ domain.ExpenseRepository = (*ExpenseRepo)(nil)

func NewExpenseRepo() *ExpenseRepo {
	return &ExpenseRepo{}
}

func (r *ExpenseRepo) Add(_ context.Context, tx domain.Transaction) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tx.ID = len(r.txs) + 1
	r.txs = append(r.txs, tx)
	return tx.ID, nil
}

func (r *ExpenseRepo) List(_ context.Context) ([]domain.Transaction, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Transaction, len(r.txs))
	copy(out, r.txs)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (r *ExpenseRepo) SumByCategory(_ context.Context, category string) (float64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var sum float64
	for _, t := range r.txs {
		if t.Category == category {
			sum += t.Amount
		}
	}
	return sum, nil
}

func (r *ExpenseRepo) ListCategories(ctx context.Context, from, to time.Time) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	seen := map[string]bool{}
	out := []string{}
	for _, t := range r.txs {
		if inPeriod(t.Date, from, to) && !seen[t.Category] {
			seen[t.Category] = true
			out = append(out, t.Category)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (r *ExpenseRepo) SumByCategoryInPeriod(ctx context.Context, category string, from, to time.Time) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var sum float64
	for _, t := range r.txs {
		if t.Category == category && inPeriod(t.Date, from, to) {
			sum += t.Amount
		}
	}
	return sum, nil
}

func inPeriod(date, from, to time.Time) bool {
	y, m, d := date.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return !day.Before(from) && !day.After(to)
}
