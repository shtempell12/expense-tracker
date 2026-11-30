package domain

import (
	"fmt"
	"strings"
	"time"
)

// Validatable — контракт для структур, которые умеют проверять свои поля.
// Validate только возвращает ошибку, логирует вызывающий код.
type Validatable interface {
	Validate() error
}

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
	if t.Date.After(time.Now()) {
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
