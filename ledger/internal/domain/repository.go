package domain

import (
	"context"
	"time"
)

// BudgetRepository — что сервису нужно от хранилища бюджетов.
type BudgetRepository interface {
	// Upsert добавляет бюджет или обновляет лимит существующей категории.
	Upsert(ctx context.Context, b Budget) error
	// GetByCategory возвращает бюджет и false, если его нет.
	GetByCategory(ctx context.Context, category string) (Budget, bool, error)
	// List возвращает все бюджеты, отсортированные по категории.
	List(ctx context.Context) ([]Budget, error)
}

// ExpenseRepository — что сервису нужно от хранилища трат.
type ExpenseRepository interface {
	// Add сохраняет транзакцию и возвращает присвоенный ID.
	Add(ctx context.Context, tx Transaction) (int, error)
	// List возвращает все транзакции, новые сверху (date DESC, id DESC).
	List(ctx context.Context) ([]Transaction, error)
	// SumByCategory — сумма всех трат категории.
	SumByCategory(ctx context.Context, category string) (float64, error)
	// ListCategories — категории, по которым были траты за [from, to].
	ListCategories(ctx context.Context, from, to time.Time) ([]string, error)
	// SumByCategoryInPeriod — сумма трат одной категории за [from, to].
	SumByCategoryInPeriod(ctx context.Context, category string, from, to time.Time) (float64, error)
}
