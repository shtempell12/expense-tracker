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

// logRecorder собирает строки лога, чтобы проверить heartbeat.
type logRecorder struct {
	mu    sync.Mutex
	lines []string
}

func (l *logRecorder) logf(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, a...))
}

func (l *logRecorder) count(substr string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		if strings.Contains(line, substr) {
			n++
		}
	}
	return n
}

func newSlowService(t *testing.T, delay time.Duration, logs *logRecorder) Service {
	t.Helper()
	s := New(memory.NewBudgetRepo(), memory.NewExpenseRepo(), nil,
		WithCategoryDelay(delay),
		WithHeartbeat(20*time.Millisecond),
		WithLogger(logs.logf),
	)
	// 20 категорий — 20 горутин
	for i := 0; i < 20; i++ {
		cat := fmt.Sprintf("cat-%02d", i)
		if _, err := s.AddTransaction(ctx, domain.Transaction{Amount: float64(i + 1), Category: cat, Date: day("2025-09-10")}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestReportConcurrentSum(t *testing.T) {
	t.Parallel()
	logs := &logRecorder{}
	s := newSlowService(t, 100*time.Millisecond, logs)

	start := time.Now()
	rep, err := s.GetReportSummary(ctx, "2025-09-01", "2025-09-30")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}

	// 1+2+...+20
	if rep.Total != 210 || len(rep.Categories) != 20 {
		t.Errorf("Total = %v, categories = %d", rep.Total, len(rep.Categories))
	}
	// последовательно было бы 20 × 100мс = 2с
	if elapsed > 1500*time.Millisecond {
		t.Errorf("categories are not calculated in parallel: took %s", elapsed)
	}
	if logs.count("calculating 20 categories") == 0 {
		t.Error("no heartbeat log during calculation")
	}
	if logs.count("heartbeat stopped: done") != 1 {
		t.Errorf("heartbeat was not stopped after success, logs: %v", logs.lines)
	}
}

func TestReportTimeout(t *testing.T) {
	logs := &logRecorder{}
	s := newSlowService(t, 5*time.Second, logs)
	before := runtime.NumGoroutine()

	tctx, cancel := context.WithTimeout(ctx, 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := s.GetReportSummary(tctx, "2025-09-01", "2025-09-30")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
	// расчёт должен оборваться сразу по ctx.Done(), а не ждать 5с
	if elapsed > 2*time.Second {
		t.Errorf("calculation was not aborted: took %s", elapsed)
	}
	if logs.count("heartbeat stopped: context deadline exceeded") != 1 {
		t.Errorf("heartbeat did not stop on timeout, logs: %v", logs.lines)
	}
	if logs.count("calculation aborted") != 1 {
		t.Errorf("no abort log, logs: %v", logs.lines)
	}

	// горутины расчёта и heartbeat не должны остаться висеть
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("goroutines leaked: before %d, after %d", before, n)
	}
}

func TestReportCancelled(t *testing.T) {
	t.Parallel()
	logs := &logRecorder{}
	s := newSlowService(t, 5*time.Second, logs)

	cctx, cancel := context.WithCancel(ctx)
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := s.GetReportSummary(cctx, "2025-09-01", "2025-09-30")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestReportAlreadyCancelledContext(t *testing.T) {
	t.Parallel()
	s := newTestService(nil)
	seedReportData(t, s)

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.GetReportSummary(cctx, "2025-09-01", "2025-09-30"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestMergeCategories(t *testing.T) {
	t.Parallel()
	got := mergeCategories(
		[]string{"еда", "кафе"},
		[]domain.Budget{{Category: "кафе"}, {Category: "транспорт"}},
	)
	want := []string{"еда", "кафе", "транспорт"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("mergeCategories = %v, want %v", got, want)
	}
}
