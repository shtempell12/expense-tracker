package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"

	"github.com/shtempell12/expense-tracker/ledger"
)

const (
	maxBulkItems = 10000
	maxBulkBody  = 5 << 20 // 5 МБ
)

// BulkCreateTransactions — POST /api/transactions/bulk?workers=N.
// Тело — JSON-массив транзакций в том же формате, что и POST /api/transactions.
// Возвращает 200 со сводкой, даже если часть элементов отклонена.
func (h *Handlers) BulkCreateTransactions(w http.ResponseWriter, r *http.Request) {
	workers, err := parseWorkers(r.URL.Query().Get("workers"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBulkBody)
	var reqs []CreateTransactionRequest
	if err := decodeJSON(r, &reqs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(reqs) == 0 {
		writeError(w, http.StatusBadRequest, "request body must be a non-empty JSON array of transactions")
		return
	}
	if len(reqs) > maxBulkItems {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many transactions: %d, max %d", len(reqs), maxBulkItems))
		return
	}

	// элементы с неверной датой отклоняем сразу, остальные отдаём в Ledger;
	// indexes[i] — индекс txs[i] во входном массиве
	txs := make([]ledger.Transaction, 0, len(reqs))
	indexes := make([]int, 0, len(reqs))
	var parseErrs []BulkErrorResponse
	for i, req := range reqs {
		tx, err := req.ToDomain()
		if err != nil {
			parseErrs = append(parseErrs, BulkErrorResponse{Index: i, Error: err.Error()})
			continue
		}
		txs = append(txs, tx)
		indexes = append(indexes, i)
	}

	sum, err := h.svc.ImportTransactions(r.Context(), txs, workers)
	resp := mergeBulkResult(len(reqs), sum, indexes, parseErrs)

	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		log.Printf("%s %s: import aborted: %v (accepted %d of %d)", r.Method, r.URL.Path, err, resp.Accepted, resp.Total)
		writeJSON(w, http.StatusGatewayTimeout, BulkTimeoutResponse{Error: "request timeout", Partial: resp})
		return
	case err != nil:
		writeServiceError(w, r, "bulk import", err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func parseWorkers(v string) (int, error) {
	if v == "" {
		return ledger.DefaultImportWorkers, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > ledger.MaxImportWorkers {
		return 0, fmt.Errorf("workers must be a number from 1 to %d, got %q", ledger.MaxImportWorkers, v)
	}
	return n, nil
}

// mergeBulkResult переводит индексы ошибок Ledger обратно в индексы
// входного массива и добавляет ошибки разбора дат.
func mergeBulkResult(total int, sum ledger.ImportSummary, indexes []int, parseErrs []BulkErrorResponse) BulkImportResponse {
	errs := make([]BulkErrorResponse, 0, len(parseErrs)+len(sum.Errors))
	errs = append(errs, parseErrs...)
	for _, e := range sum.Errors {
		errs = append(errs, BulkErrorResponse{Index: indexes[e.Index], Error: e.Error})
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Index < errs[j].Index })

	return BulkImportResponse{
		Total:    total,
		Accepted: sum.Accepted,
		Rejected: sum.Rejected + len(parseErrs),
		Errors:   errs,
	}
}
