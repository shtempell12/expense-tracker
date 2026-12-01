package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

const (
	DefaultImportWorkers = 4
	MaxImportWorkers     = 32
)

type importJob struct {
	index int
	tx    domain.Transaction
}

type importResult struct {
	index int
	err   error // nil — транзакция сохранена
}

// ImportTransactions конкурентно добавляет пачку транзакций через пул
// воркеров:
//
//	producer ──jobs──► N воркеров ──results──► collector
//
// Воркер валидирует транзакцию, проверяет бюджет и сохраняет её (та же
// логика, что в AddTransaction). Счётчики accepted/rejected увеличиваются
// атомарно в воркерах, список ошибок собирает один коллектор.
//
// При отмене ctx воркеры перестают брать задания, метод возвращает
// частичную сводку и ошибку контекста.
func (s *ledgerService) ImportTransactions(ctx context.Context, txs []domain.Transaction, workers int) (domain.ImportSummary, error) {
	if workers <= 0 {
		workers = DefaultImportWorkers
	}
	if workers > MaxImportWorkers {
		workers = MaxImportWorkers
	}
	if workers > len(txs) {
		workers = len(txs)
	}

	jobs := make(chan importJob)
	results := make(chan importResult)

	var accepted, rejected int64

	// producer: отправляет задания и закрывает jobs
	go func() {
		defer close(jobs)
		for i, tx := range txs {
			select {
			case <-ctx.Done():
				return
			case jobs <- importJob{index: i, tx: tx}:
			}
		}
	}()

	// воркеры
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.importWorker(ctx, jobs, results, &accepted, &rejected)
		}()
	}

	// results закрываем, когда все воркеры вышли
	go func() {
		wg.Wait()
		close(results)
	}()

	// collector: единственный, кто пишет в срез ошибок
	collected := make(chan []domain.ImportError)
	go func() {
		var errs []domain.ImportError
		for r := range results {
			if r.err != nil {
				errs = append(errs, domain.ImportError{Index: r.index, Error: r.err.Error()})
			}
		}
		collected <- errs
	}()
	errs := <-collected // коллектор завершился ⇒ results закрыт ⇒ воркеры вышли

	sort.Slice(errs, func(i, j int) bool { return errs[i].Index < errs[j].Index })
	summary := domain.ImportSummary{
		Total:    len(txs),
		Accepted: int(atomic.LoadInt64(&accepted)),
		Rejected: int(atomic.LoadInt64(&rejected)),
		Errors:   errs,
	}
	if summary.Errors == nil {
		summary.Errors = []domain.ImportError{}
	}

	if summary.Accepted > 0 {
		s.invalidatePrefix(context.WithoutCancel(ctx), reportPrefix)
	}
	s.logf("import: total %d, accepted %d, rejected %d, workers %d",
		summary.Total, summary.Accepted, summary.Rejected, workers)

	if err := ctx.Err(); err != nil {
		s.logf("import: aborted: %v (processed %d of %d)", err, summary.Accepted+summary.Rejected, summary.Total)
		return summary, err
	}
	return summary, nil
}

func (s *ledgerService) importWorker(ctx context.Context, jobs <-chan importJob, results chan<- importResult, accepted, rejected *int64) {
	for {
		var job importJob
		select {
		case <-ctx.Done():
			return
		case j, ok := <-jobs:
			if !ok {
				return
			}
			job = j
		}

		_, err := s.addTransaction(ctx, job.tx)
		if err != nil && ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			// не успели из-за отмены — это не отказ по данным
			return
		}

		if err != nil {
			atomic.AddInt64(rejected, 1)
		} else {
			atomic.AddInt64(accepted, 1)
		}

		// results читает коллектор до закрытия канала, поэтому отправка
		// не блокируется навсегда даже при отмене
		results <- importResult{index: job.index, err: err}
	}
}
