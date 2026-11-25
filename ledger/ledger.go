package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

var (
	transactions = []Transaction{}
	budgets      = map[string]Budget{}
)

// now вынесен в переменную, чтобы в тестах можно было подменить время.
var now = time.Now

func AddTransaction(tx Transaction) error {
	if err := tx.Validate(); err != nil {
		return err
	}

	if b, ok := budgets[tx.Category]; ok {
		spent := spentByCategory(tx.Category)
		if spent+tx.Amount > b.Limit {
			return fmt.Errorf("%w: category %q, limit %.2f, spent %.2f, new %.2f",
				ErrBudgetExceeded, tx.Category, b.Limit, spent, tx.Amount)
		}
	}

	tx.ID = len(transactions) + 1
	transactions = append(transactions, tx)
	return nil
}

// ListTransactions возвращает копию, чтобы снаружи нельзя было
// поменять хранилище.
func ListTransactions() []Transaction {
	out := make([]Transaction, len(transactions))
	copy(out, transactions)
	return out
}

// SetBudget добавляет бюджет или обновляет лимит, если для категории
// он уже есть.
func SetBudget(b Budget) error {
	if err := b.Validate(); err != nil {
		return err
	}
	budgets[b.Category] = b
	return nil
}

func GetBudget(category string) (Budget, bool) {
	b, ok := budgets[category]
	return b, ok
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

func spentByCategory(category string) float64 {
	var sum float64
	for _, t := range transactions {
		if t.Category == category {
			sum += t.Amount
		}
	}
	return sum
}
