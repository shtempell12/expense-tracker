// Package ledger — публичная точка входа в сервис Ledger для других
// модулей (Gateway). Внутренние слои лежат в internal/ и снаружи
// недоступны: здесь только интерфейс сервиса, доменные типы и фабрика.
package ledger

import (
	"context"
	"io"

	"github.com/shtempell12/expense-tracker/ledger/internal/app"
	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
	"github.com/shtempell12/expense-tracker/ledger/internal/service"
)

type (
	Service        = service.Service
	Transaction    = domain.Transaction
	Budget         = domain.Budget
	ReportSummary  = domain.ReportSummary
	CategoryReport = domain.CategoryReport
	Validatable    = domain.Validatable
	ImportSummary  = domain.ImportSummary
	ImportError    = domain.ImportError
)

const (
	DefaultImportWorkers = service.DefaultImportWorkers
	MaxImportWorkers     = service.MaxImportWorkers
)

var (
	ErrBudgetExceeded = domain.ErrBudgetExceeded
	ErrInvalidPeriod  = domain.ErrInvalidPeriod
)

// New собирает сервис по переменным окружения (DATABASE_URL / DB_*,
// REDIS_*). Возвращает сервис, функцию закрытия ресурсов и ошибку.
func New(ctx context.Context) (Service, func(), error) {
	cfg, err := app.ConfigFromEnv()
	if err != nil {
		return nil, nil, err
	}
	return app.New(ctx, cfg)
}

// NewInMemory — сервис без базы, данные в памяти. Для тестов.
func NewInMemory() Service {
	return app.NewInMemory()
}

func LoadBudgets(ctx context.Context, s Service, r io.Reader) error {
	return service.LoadBudgets(ctx, s, r)
}

func CheckValid(v Validatable) error {
	return domain.CheckValid(v)
}
