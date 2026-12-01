package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

// GetReportSummary считает траты по категориям за [from, to] (YYYY-MM-DD),
// процент выполнения бюджета и общий итог. Суммы по категориям считаются
// параллельно (горутина на категорию). Результат кешируется по ключу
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
		s.logf("report %s..%s: cache hit", from, to)
		rep.FromCache = true
		return rep, nil
	}
	if s.cache != nil {
		s.logf("report %s..%s: cache miss", from, to)
	}

	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return domain.ReportSummary{}, fmt.Errorf("list budgets: %w", err)
	}
	spent, err := s.SpentByCategory(ctx, fromDate, toDate, budgets)
	if err != nil {
		return domain.ReportSummary{}, err
	}

	rep = buildReport(from, to, spent, budgets)
	s.cacheSet(ctx, key, rep, reportTTL)
	return rep, nil
}

// SpentByCategory считает сумму трат за период по каждой категории.
// Категории — те, по которым были траты, плюс категории с бюджетом.
// Для каждой категории запускается своя горутина, пока они работают —
// heartbeat пишет в лог. При отмене ctx горутины выходят как можно раньше,
// а метод возвращает ошибку контекста.
func (s *ledgerService) SpentByCategory(ctx context.Context, from, to time.Time, budgets []domain.Budget) (map[string]float64, error) {
	cats, err := s.expenses.ListCategories(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	cats = mergeCategories(cats, budgets)

	stopHeartbeat := s.startHeartbeat(ctx, len(cats))
	defer stopHeartbeat()

	// каждая горутина пишет только в свою ячейку — гонок нет
	sums := make([]float64, len(cats))
	errs := make([]error, len(cats))

	var wg sync.WaitGroup
	for i, cat := range cats {
		wg.Add(1)
		go func(i int, cat string) {
			defer wg.Done()
			sums[i], errs[i] = s.sumCategory(ctx, cat, from, to)
		}(i, cat)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		s.logf("report: calculation aborted: %v", err)
		return nil, err
	}
	out := make(map[string]float64, len(cats))
	for i, cat := range cats {
		if errs[i] != nil {
			return nil, fmt.Errorf("sum for %q: %w", cat, errs[i])
		}
		out[cat] = sums[i]
	}
	return out, nil
}

func (s *ledgerService) sumCategory(ctx context.Context, cat string, from, to time.Time) (float64, error) {
	if s.categoryDelay > 0 {
		t := time.NewTimer(s.categoryDelay)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-t.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.expenses.SumByCategoryInPeriod(ctx, cat, from, to)
}

// startHeartbeat запускает горутину, которая раз в s.heartbeat пишет
// в лог, что идёт расчёт. Возвращает функцию остановки: она гасит тикер
// и ждёт, пока горутина завершится.
func (s *ledgerService) startHeartbeat(ctx context.Context, n int) func() {
	done := make(chan struct{})
	exited := make(chan struct{})

	go func() {
		defer close(exited)
		ticker := time.NewTicker(s.heartbeat)
		defer ticker.Stop()

		start := time.Now()
		for {
			select {
			case <-ticker.C:
				s.logf("report: calculating %d categories... %s", n, time.Since(start).Round(time.Millisecond))
			case <-ctx.Done():
				s.logf("report: heartbeat stopped: %v", ctx.Err())
				return
			case <-done:
				s.logf("report: heartbeat stopped: done in %s", time.Since(start).Round(time.Millisecond))
				return
			}
		}
	}()

	return func() {
		close(done)
		<-exited
	}
}

func mergeCategories(cats []string, budgets []domain.Budget) []string {
	seen := make(map[string]bool, len(cats)+len(budgets))
	out := make([]string, 0, len(cats)+len(budgets))
	for _, c := range cats {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, b := range budgets {
		if !seen[b.Category] {
			seen[b.Category] = true
			out = append(out, b.Category)
		}
	}
	return out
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
