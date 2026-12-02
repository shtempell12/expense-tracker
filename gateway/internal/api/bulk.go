package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const (
	maxBulkItems   = 10000
	maxBulkBody    = 5 << 20 // 5 МБ
	maxBulkWorkers = 32      // как MaxImportWorkers в Ledger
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

	in := &ledgerv1.ImportTransactionsRequest{
		Workers:      int32(workers),
		Transactions: make([]*ledgerv1.CreateTransactionRequest, 0, len(reqs)),
	}
	for _, req := range reqs {
		in.Transactions = append(in.Transactions, req.ToProto())
	}

	out, err := h.ledger.ImportTransactions(r.Context(), in)
	if err != nil {
		st := status.Convert(err)
		if st.Code() == codes.DeadlineExceeded || st.Code() == codes.Canceled {
			// Ledger кладёт то, что успел импортировать, в details статуса
			partial := BulkImportResponse{Total: len(reqs), Errors: []BulkErrorResponse{}}
			for _, d := range st.Details() {
				if p, ok := d.(*ledgerv1.ImportTransactionsResponse); ok {
					partial = NewBulkImportResponse(p)
				}
			}
			log.Printf("%s %s: import aborted: %v (accepted %d of %d)", r.Method, r.URL.Path, err, partial.Accepted, partial.Total)
			writeJSON(w, http.StatusGatewayTimeout, BulkTimeoutResponse{Error: "request timeout", Partial: partial})
			return
		}
		writeGRPCError(w, r, "bulk import", err)
		return
	}

	writeJSON(w, http.StatusOK, NewBulkImportResponse(out))
}

// parseWorkers: пусто — 0 (Ledger возьмёт значение по умолчанию).
func parseWorkers(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxBulkWorkers {
		return 0, fmt.Errorf("workers must be a number from 1 to %d, got %q", maxBulkWorkers, v)
	}
	return n, nil
}
