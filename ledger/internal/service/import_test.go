package service

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
	"github.com/shtempell12/expense-tracker/ledger/internal/repository/memory"
)

func TestImportTransactions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		txs          []domain.Transaction
		workers      int
		wantAccepted int
		wantRejected int
		wantIndexes  []int
	}{
		{
			name: "all ok",
			txs: []domain.Transaction{
				{Amount: 100, Category: "еда", Date: day("2025-09-10")},
				{Amount: 200, Category: "кафе", Date: day("2025-09-11")},
				{Amount: 300, Category: "транспорт", Date: day("2025-09-12")},
			},
			workers:      2,
			wantAccepted: 3,
		},
		{
			name: "partial reject",
			txs: []domain.Transaction{
				{Amount: 100, Category: "еда", Date: day("2025-09-10")},
				{Amount: 0, Category: "еда", Date: day("2025-09-10")}, // 1: amount
				{Amount: 50, Category: "", Date: day("2025-09-10")},   // 2: category
				{Amount: 10, Category: "кафе", Date: day("2025-09-10")},
				{Amount: 10, Category: "кафе"}, // 4: date
			},
			workers:      4,
			wantAccepted: 2,
			wantRejected: 3,
			wantIndexes:  []int{1, 2, 4},
		},
		{
			name:    "empty input",
			txs:     nil,
			workers: 4,
		},
		{
			name:         "workers <= 0 uses default",
			txs:          []domain.Transaction{{Amount: 1, Category: "еда", Date: day("2025-09-10")}},
			workers:      0,
			wantAccepted: 1,
		},
		{
			name:         "workers above max",
			txs:          []domain.Transaction{{Amount: 1, Category: "еда", Date: day("2025-09-10")}},
			workers:      1000,
			wantAccepted: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestService(nil)

			sum, err := s.ImportTransactions(ctx, tt.txs, tt.workers)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if sum.Total != len(tt.txs) || sum.Accepted != tt.wantAccepted || sum.Rejected != tt.wantRejected {
				t.Errorf("summary = %+v, want accepted %d rejected %d", sum, tt.wantAccepted, tt.wantRejected)
			}
			if len(sum.Errors) != len(tt.wantIndexes) {
				t.Fatalf("errors = %+v, want indexes %v", sum.Errors, tt.wantIndexes)
			}
			for i, idx := range tt.wantIndexes {
				if sum.Errors[i].Index != idx || sum.Errors[i].Error == "" {
					t.Errorf("errors[%d] = %+v, want index %d", i, sum.Errors[i], idx)
				}
			}
			if got := countTransactions(t, s); got != tt.wantAccepted {
				t.Errorf("saved %d transactions, want %d", got, tt.wantAccepted)
			}
		})
	}
}

// Бюджет 100, 50 транзакций по 10 параллельно — пройти должны ровно 10.
// Без мьютекса на категорию воркеры одновременно видят «лимит не
// превышен» и сохраняют больше.
func TestImportRespectsBudgetUnderConcurrency(t *testing.T) {
	t.Parallel()
	for run := 0; run < 20; run++ {
		s := newTestService(nil)
		mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 100})

		txs := make([]domain.Transaction, 50)
		for i := range txs {
			txs[i] = domain.Transaction{Amount: 10, Category: "еда", Date: day("2025-09-10")}
		}

		sum, err := s.ImportTransactions(ctx, txs, 16)
		if err != nil {
			t.Fatal(err)
		}
		if sum.Accepted != 10 || sum.Rejected != 40 {
			t.Fatalf("run %d: accepted %d, rejected %d, want 10/40", run, sum.Accepted, sum.Rejected)
		}
		for _, e := range sum.Errors {
			if !strings.HasPrefix(e.Error, domain.ErrBudgetExceeded.Error()) {
				t.Fatalf("unexpected error: %s", e.Error)
			}
		}
	}
}

// Параллельные одиночные AddTransaction тоже не должны превышать бюджет.
func TestAddTransactionConcurrentBudget(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)
	mustSetBudget(t, s, domain.Budget{Category: "еда", Limit: 100})

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.AddTransaction(ctx, domain.Transaction{Amount: 10, Category: "еда", Date: day("2025-09-10")})
		}()
	}
	wg.Wait()

	if got := countTransactions(t, s); got != 10 {
		t.Errorf("saved %d transactions, want 10", got)
	}
}

// slowExpenses тормозит подсчёт суммы по категории (шаг перед вставкой),
// чтобы успеть отменить импорт.
type slowExpenses struct {
	*memory.ExpenseRepo
	delay time.Duration
}

func (r slowExpenses) SumByCategory(ctx context.Context, category string) (float64, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-time.After(r.delay):
		return r.ExpenseRepo.SumByCategory(ctx, category)
	}
}

func TestImportCancelled(t *testing.T) {
	before := runtime.NumGoroutine()

	budgets := memory.NewBudgetRepo()
	s := New(budgets, slowExpenses{memory.NewExpenseRepo(), 20 * time.Millisecond}, nil,
		WithLogger(func(string, ...any) {}))

	txs := make([]domain.Transaction, 1000)
	for i := range txs {
		cat := fmt.Sprintf("cat-%d", i%10)
		txs[i] = domain.Transaction{Amount: 1, Category: cat, Date: day("2025-09-10")}
		// бюджет нужен, чтобы сервис дошёл до SumByCategory
		_ = budgets.Upsert(ctx, domain.Budget{Category: cat, Limit: 1e9})
	}

	tctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	sum, err := s.ImportTransactions(tctx, txs, 4)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	// 1000 × 20мс / 4 воркера = 5с, а должны выйти почти сразу
	if elapsed > 2*time.Second {
		t.Errorf("import was not cancelled: took %s", elapsed)
	}
	// частичный результат: обработана только часть, отказов по данным нет
	if sum.Total != 1000 || sum.Accepted >= 1000 || sum.Rejected != 0 {
		t.Errorf("partial summary = total %d, accepted %d, rejected %d", sum.Total, sum.Accepted, sum.Rejected)
	}
	if got := countTransactions(t, s); got != sum.Accepted {
		t.Errorf("saved %d, summary says %d", got, sum.Accepted)
	}

	// producer, воркеры, коллектор — все должны завершиться
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("goroutines leaked: before %d, after %d", before, n)
	}
}

func TestImportInvalidatesReportCache(t *testing.T) {
	t.Parallel()
	fc := newFakeCache()
	s := newTestService(fc)

	if _, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportTransactions(ctx, []domain.Transaction{{Amount: 5, Category: "еда", Date: day("2025-09-10")}}, 2); err != nil {
		t.Fatal(err)
	}
	rep, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	if err != nil {
		t.Fatal(err)
	}
	if rep.FromCache || rep.Total != 5 {
		t.Errorf("report after import: FromCache=%v Total=%v", rep.FromCache, rep.Total)
	}
}
