package domain

import (
	"context"
	"time"
)

type BudgetRepository interface {
	// добавить или обновить
	Upsert(ctx context.Context, b Budget) error
	// false если бюджета нет
	GetByCategory(ctx context.Context, category string) (Budget, bool, error)
	List(ctx context.Context) ([]Budget, error)
}

type ExpenseRepository interface {
	Add(ctx context.Context, tx Transaction) (int, error)
	// новые сверху
	List(ctx context.Context) ([]Transaction, error)
	SumByCategory(ctx context.Context, category string) (float64, error)
	// категории где были траты за период
	ListCategories(ctx context.Context, from, to time.Time) ([]string, error)
	SumByCategoryInPeriod(ctx context.Context, category string, from, to time.Time) (float64, error)
}
