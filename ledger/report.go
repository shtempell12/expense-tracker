package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"time"
)

var ErrInvalidPeriod = errors.New("invalid period")

type CategoryReport struct {
	Category string  `json:"category"`
	Spent    float64 `json:"spent"`
	Limit    float64 `json:"limit,omitempty"`   // 0 — бюджета нет
	Percent  float64 `json:"percent,omitempty"` // процент использования бюджета
}

type ReportSummary struct {
	From       string           `json:"from"`
	To         string           `json:"to"`
	Total      float64          `json:"total"`
	Categories []CategoryReport `json:"categories"`

	// FromCache — признак, что отчёт взят из Redis. В кеш не пишется.
	FromCache bool `json:"-"`
}

// Cache — минимальный key-value кеш с TTL. Реализация — internal/cache (Redis).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	DeletePrefix(ctx context.Context, prefix string) error
}

// GetReportSummary считает траты по категориям за период [from, to]
// (даты YYYY-MM-DD), процент выполнения бюджета и общий итог.
// Результат кешируется в Redis по ключу report:summary:<from>:<to>.
func GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	fromDate, err := time.Parse("2006-01-02", from)
	if err != nil {
		return ReportSummary{}, fmt.Errorf("%w: from must be YYYY-MM-DD, got %q", ErrInvalidPeriod, from)
	}
	toDate, err := time.Parse("2006-01-02", to)
	if err != nil {
		return ReportSummary{}, fmt.Errorf("%w: to must be YYYY-MM-DD, got %q", ErrInvalidPeriod, to)
	}
	if toDate.Before(fromDate) {
		return ReportSummary{}, fmt.Errorf("%w: from must not be after to", ErrInvalidPeriod)
	}

	key := reportPrefix + from + ":" + to

	var rep ReportSummary
	if cacheGet(ctx, key, &rep) {
		log.Printf("report %s..%s: cache hit", from, to)
		rep.FromCache = true
		return rep, nil
	}
	if cache != nil {
		log.Printf("report %s..%s: cache miss", from, to)
	}

	spent, err := store.SpentByCategoryInPeriod(ctx, fromDate, toDate)
	if err != nil {
		return ReportSummary{}, fmt.Errorf("spent by category: %w", err)
	}
	budgets, err := store.ListBudgets(ctx)
	if err != nil {
		return ReportSummary{}, fmt.Errorf("list budgets: %w", err)
	}

	rep = buildReport(from, to, spent, budgets)
	cacheSet(ctx, key, rep, reportTTL)
	return rep, nil
}

func buildReport(from, to string, spent map[string]float64, budgets []Budget) ReportSummary {
	limits := make(map[string]float64, len(budgets))
	for _, b := range budgets {
		limits[b.Category] = b.Limit
	}

	rep := ReportSummary{From: from, To: to, Categories: []CategoryReport{}}
	for cat, sum := range spent {
		cr := CategoryReport{Category: cat, Spent: round2(sum)}
		if l, ok := limits[cat]; ok {
			cr.Limit = l
			cr.Percent = round2(sum / l * 100)
		}
		rep.Categories = append(rep.Categories, cr)
		rep.Total += sum
	}
	// категории с бюджетом, но без трат — тоже показываем (0%)
	for cat, l := range limits {
		if _, ok := spent[cat]; !ok {
			rep.Categories = append(rep.Categories, CategoryReport{Category: cat, Limit: l})
		}
	}
	rep.Total = round2(rep.Total)

	sort.Slice(rep.Categories, func(i, j int) bool {
		if rep.Categories[i].Spent != rep.Categories[j].Spent {
			return rep.Categories[i].Spent > rep.Categories[j].Spent
		}
		return rep.Categories[i].Category < rep.Categories[j].Category
	})
	return rep
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// cacheGet читает JSON из кеша. Ошибки кеша не ломают запрос —
// просто идём в базу.
func cacheGet(ctx context.Context, key string, dst any) bool {
	if cache == nil {
		return false
	}
	data, ok, err := cache.Get(ctx, key)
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

func cacheSet(ctx context.Context, key string, v any, ttl time.Duration) {
	if cache == nil {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("cache encode %s: %v", key, err)
		return
	}
	if err := cache.Set(ctx, key, data, ttl); err != nil {
		log.Printf("cache set %s: %v", key, err)
	}
}
