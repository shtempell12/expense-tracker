package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"time"
)

var ErrBudgetExceeded = errors.New("budget exceeded")

type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        time.Time
}

type Budget struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period,omitempty"`
}

// now вынесен в переменную, чтобы в тестах можно было подменить время.
var now = time.Now

const (
	opTimeout    = 5 * time.Second
	budgetsKey   = "budgets:all"
	budgetsTTL   = 30 * time.Second
	reportPrefix = "report:summary:"
	reportTTL    = 30 * time.Second
)

// AddTransaction проверяет транзакцию и бюджет категории и сохраняет её.
// Возвращает сохранённую транзакцию с присвоенным ID.
func AddTransaction(tx Transaction) (Transaction, error) {
	if err := tx.Validate(); err != nil {
		return Transaction{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	b, ok, err := store.GetBudget(ctx, tx.Category)
	if err != nil {
		return Transaction{}, fmt.Errorf("get budget: %w", err)
	}
	if ok {
		spent, err := store.SpentByCategory(ctx, tx.Category)
		if err != nil {
			return Transaction{}, fmt.Errorf("spent by category: %w", err)
		}
		if spent+tx.Amount > b.Limit {
			return Transaction{}, fmt.Errorf("%w: category %q, limit %.2f, spent %.2f, new %.2f",
				ErrBudgetExceeded, tx.Category, b.Limit, spent, tx.Amount)
		}
	}

	id, err := store.InsertTransaction(ctx, tx)
	if err != nil {
		return Transaction{}, fmt.Errorf("insert transaction: %w", err)
	}
	tx.ID = id

	// новая трата меняет отчёты — сбрасываем их кеш
	invalidate(ctx, func(c Cache) error { return c.DeletePrefix(ctx, reportPrefix) })
	return tx, nil
}

// ListTransactions возвращает транзакции, новые сверху.
func ListTransactions() ([]Transaction, error) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	return store.ListTransactions(ctx)
}

// SetBudget добавляет бюджет или обновляет лимит, если для категории
// он уже есть (upsert).
func SetBudget(b Budget) error {
	if err := b.Validate(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	if err := store.UpsertBudget(ctx, b); err != nil {
		return fmt.Errorf("upsert budget: %w", err)
	}
	invalidate(ctx, func(c Cache) error {
		if err := c.Delete(ctx, budgetsKey); err != nil {
			return err
		}
		return c.DeletePrefix(ctx, reportPrefix)
	})
	return nil
}

// ListBudgets возвращает все бюджеты, отсортированные по категории.
// Список кешируется в Redis на budgetsTTL.
func ListBudgets() ([]Budget, error) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	var list []Budget
	if cacheGet(ctx, budgetsKey, &list) {
		return list, nil
	}

	list, err := store.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	cacheSet(ctx, budgetsKey, list, budgetsTTL)
	return list, nil
}

func GetBudget(category string) (Budget, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	return store.GetBudget(ctx, category)
}

// LoadBudgets читает JSON-массив бюджетов и добавляет каждый через SetBudget.
func LoadBudgets(r io.Reader) error {
	var list []Budget
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return fmt.Errorf("parse budgets json: %w", err)
	}
	for i, b := range list {
		if err := SetBudget(b); err != nil {
			return fmt.Errorf("budget #%d: %w", i+1, err)
		}
	}
	return nil
}

func invalidate(ctx context.Context, fn func(Cache) error) {
	if cache == nil {
		return
	}
	if err := fn(cache); err != nil {
		log.Printf("cache invalidate: %v", err)
	}
}
