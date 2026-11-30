package service

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

// GetReportSummary считает траты по категориям за [from, to] (YYYY-MM-DD),
// процент выполнения бюджета и общий итог. Кешируется по ключу
// report:summary:<from>:<to>.
func (s *ledgerService) GetReportSummary(ctx context.Context, from, to string) (domain.ReportSummary, error) {
	fromDate, err := time.Parse("2006-01-02", from)
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("%w: from must be YYYY-MM-DD, got %q", domain.ErrInvalidPeriod, from)
	}
	toDate, err := time.Parse("2006-01-02", to)
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("%w: to must be YYYY-MM-DD, got %q", domain.ErrInvalidPeriod, to)
	}
	if toDate.Before(fromDate) {
		return domain.ReportSummary{}, fmt.Errorf("%w: from must not be after to", domain.ErrInvalidPeriod)
	}

	key := reportPrefix + from + ":" + to

	var rep domain.ReportSummary
	if s.cacheGet(ctx, key, &rep) {
		log.Printf("report %s..%s: cache hit", from, to)
		rep.FromCache = true
		return rep, nil
	}
	if s.cache != nil {
		log.Printf("report %s..%s: cache miss", from, to)
	}

	spent, err := s.expenses.SumByCategoryInPeriod(ctx, fromDate, toDate)
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("sum by category: %w", err)
	}
	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("list budgets: %w", err)
	}

	rep = buildReport(from, to, spent, budgets)
	s.cacheSet(ctx, key, rep, reportTTL)
	return rep, nil
}

func buildReport(from, to string, spent map[string]float64, budgets []domain.Budget) domain.ReportSummary {
	limits := make(map[string]float64, len(budgets))
	for _, b := range budgets {
		limits[b.Category] = b.Limit
	}

	rep := domain.ReportSummary{From: from, To: to, Categories: []domain.CategoryReport{}}
	for cat, sum := range spent {
		cr := domain.CategoryReport{Category: cat, Spent: round2(sum)}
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
			rep.Categories = append(rep.Categories, domain.CategoryReport{Category: cat, Limit: l})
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
