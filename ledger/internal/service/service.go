// Package service — бизнес-логика Ledger. С данными работает только
// через доменные интерфейсы репозиториев.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

// Service — то, чем пользуются внешние слои (Gateway).
type Service interface {
	SetBudget(ctx context.Context, b domain.Budget) (domain.Budget, error)
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
	GetReportSummary(ctx context.Context, from, to string) (domain.ReportSummary, error)
}

// Cache — key-value кеш с TTL (реализация — Redis в internal/cache).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	DeletePrefix(ctx context.Context, prefix string) error
}

const (
	budgetsKey   = "budgets:all"
	budgetsTTL   = 30 * time.Second
	reportPrefix = "report:summary:"
	reportTTL    = 30 * time.Second
)

type ledgerService struct {
	budgets  domain.BudgetRepository
	expenses domain.ExpenseRepository
	cache    Cache // может быть nil — тогда без кеша
}

// New собирает сервис из репозиториев. cache можно передать nil.
func New(budgets domain.BudgetRepository, expenses domain.ExpenseRepository, cache Cache) Service {
	return &ledgerService{budgets: budgets, expenses: expenses, cache: cache}
}

func (s *ledgerService) SetBudget(ctx context.Context, b domain.Budget) (domain.Budget, error) {
	if err := b.Validate(); err != nil {
		return domain.Budget{}, err
	}
	if err := s.budgets.Upsert(ctx, b); err != nil {
		return domain.Budget{}, fmt.Errorf("upsert budget: %w", err)
	}
	s.invalidate(ctx, budgetsKey)
	s.invalidatePrefix(ctx, reportPrefix)
	return b, nil
}

func (s *ledgerService) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	var list []domain.Budget
	if s.cacheGet(ctx, budgetsKey, &list) {
		return list, nil
	}
	list, err := s.budgets.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	s.cacheSet(ctx, budgetsKey, list, budgetsTTL)
	return list, nil
}

// AddTransaction: валидация, затем правило бюджета — сумма трат категории
// вместе с новой транзакцией не должна превышать лимит.
func (s *ledgerService) AddTransaction(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, err
	}

	b, ok, err := s.budgets.GetByCategory(ctx, tx.Category)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get budget: %w", err)
	}
	if ok {
		spent, err := s.expenses.SumByCategory(ctx, tx.Category)
		if err != nil {
			return domain.Transaction{}, fmt.Errorf("sum by category: %w", err)
		}
		if spent+tx.Amount > b.Limit {
			return domain.Transaction{}, fmt.Errorf("%w: category %q, limit %.2f, spent %.2f, new %.2f",
				domain.ErrBudgetExceeded, tx.Category, b.Limit, spent, tx.Amount)
		}
	}

	id, err := s.expenses.Add(ctx, tx)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("add transaction: %w", err)
	}
	tx.ID = id

	s.invalidatePrefix(ctx, reportPrefix)
	return tx, nil
}

func (s *ledgerService) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	list, err := s.expenses.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	return list, nil
}

// LoadBudgets читает JSON-массив бюджетов и сохраняет каждый через SetBudget.
func LoadBudgets(ctx context.Context, s Service, r io.Reader) error {
	var list []domain.Budget
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return fmt.Errorf("parse budgets json: %w", err)
	}
	for i, b := range list {
		if _, err := s.SetBudget(ctx, b); err != nil {
			return fmt.Errorf("budget #%d: %w", i+1, err)
		}
	}
	return nil
}

// --- кеш: ошибки кеша не ломают запрос, просто идём в базу ---

func (s *ledgerService) cacheGet(ctx context.Context, key string, dst any) bool {
	if s.cache == nil {
		return false
	}
	data, ok, err := s.cache.Get(ctx, key)
	if err != nil {
		log.Printf("cache get %s: %v", key, err)
		return false
	}
	if !ok {
		return false
	}
	if err := json.Unmarshal(data, dst); err != nil {
		log.Printf("cache decode %s: %v", key, err)
		return false
	}
	return true
}

func (s *ledgerService) cacheSet(ctx context.Context, key string, v any, ttl time.Duration) {
	if s.cache == nil {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("cache encode %s: %v", key, err)
		return
	}
	if err := s.cache.Set(ctx, key, data, ttl); err != nil {
		log.Printf("cache set %s: %v", key, err)
	}
}

func (s *ledgerService) invalidate(ctx context.Context, keys ...string) {
	if s.cache == nil {
		return
	}
	if err := s.cache.Delete(ctx, keys...); err != nil {
		log.Printf("cache delete: %v", err)
	}
}

func (s *ledgerService) invalidatePrefix(ctx context.Context, prefix string) {
	if s.cache == nil {
		return
	}
	if err := s.cache.DeletePrefix(ctx, prefix); err != nil {
		log.Printf("cache delete %s*: %v", prefix, err)
	}
}
