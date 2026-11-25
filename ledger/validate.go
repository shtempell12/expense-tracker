package ledger

import (
	"errors"
	"fmt"
	"strings"
)

// Validatable — контракт для структур, которые умеют проверять свои поля.
// Validate только возвращает ошибку, логирует вызывающий код.
type Validatable interface {
	Validate() error
}

var (
	ErrInvalidAmount   = errors.New("amount must be positive")
	ErrInvalidLimit    = errors.New("limit must be positive")
	ErrEmptyCategory   = errors.New("category must not be empty")
	ErrEmptyDate       = errors.New("date must be set")
	ErrDateInTheFuture = errors.New("date must not be in the future")
)

func (t Transaction) Validate() error {
	if t.Amount <= 0 {
		return fmt.Errorf("transaction: %w, got %.2f", ErrInvalidAmount, t.Amount)
	}
	if strings.TrimSpace(t.Category) == "" {
		return fmt.Errorf("transaction: %w", ErrEmptyCategory)
	}
	if t.Date.IsZero() {
		return fmt.Errorf("transaction: %w", ErrEmptyDate)
	}
	if t.Date.After(now()) {
		return fmt.Errorf("transaction: %w", ErrDateInTheFuture)
	}
	return nil
}

func (b Budget) Validate() error {
	if strings.TrimSpace(b.Category) == "" {
		return fmt.Errorf("budget: %w", ErrEmptyCategory)
	}
	if b.Limit <= 0 {
		return fmt.Errorf("budget: %w, got %.2f", ErrInvalidLimit, b.Limit)
	}
	return nil
}

// CheckValid работает с любым типом, реализующим Validatable.
func CheckValid(v Validatable) error {
	return v.Validate()
}
