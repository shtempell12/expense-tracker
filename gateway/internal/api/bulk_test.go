package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

func TestBulkCreateTransactions(t *testing.T) {
	t.Parallel()

	t.Run("mixed", func(t *testing.T) {
		t.Parallel()
		router, svc := newTestRouter()
		doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":1000}`)

		body := `[
			{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"},
			{"amount":0,"category":"еда","date":"2025-09-10"},
			{"amount":100,"category":"кафе","date":"10.09.2025"},
			{"amount":600,"category":"еда","date":"2025-09-11"},
			{"amount":300,"category":"транспорт","date":"2025-09-12"}
		]`
		rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk?workers=3", body)
		checkResponse(t, rec, http.StatusOK)

		resp := decode[BulkImportResponse](t, rec)
		if resp.Total != 5 || resp.Accepted != 2 || resp.Rejected != 3 {
			t.Fatalf("summary = %+v", resp)
		}
		// 1 — нулевая сумма, 2 — дата, 3 — бюджет (450+600 > 1000)
		wantIdx := []int{1, 2, 3}
		wantErr := []string{"amount must be positive", "YYYY-MM-DD", "budget exceeded"}
		for i := range wantIdx {
			if resp.Errors[i].Index != wantIdx[i] || !strings.Contains(resp.Errors[i].Error, wantErr[i]) {
				t.Errorf("errors[%d] = %+v, want index %d, error %q", i, resp.Errors[i], wantIdx[i], wantErr[i])
			}
		}
		if n := len(mustTransactions(t, svc)); n != 2 {
			t.Errorf("saved %d transactions, want 2", n)
		}
	})

	t.Run("all accepted, default workers", func(t *testing.T) {
		t.Parallel()
		router, svc := newTestRouter()

		items := make([]string, 100)
		for i := range items {
			items[i] = fmt.Sprintf(`{"amount":%d,"category":"cat-%d","date":"2025-09-10"}`, i+1, i%7)
		}
		rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk", "["+strings.Join(items, ",")+"]")
		checkResponse(t, rec, http.StatusOK)

		resp := decode[BulkImportResponse](t, rec)
		if resp.Accepted != 100 || resp.Rejected != 0 || len(resp.Errors) != 0 {
			t.Errorf("summary = %+v", resp)
		}
		if strings.Contains(rec.Body.String(), `"errors":null`) {
			t.Error("errors must be [], not null")
		}
		if n := len(mustTransactions(t, svc)); n != 100 {
			t.Errorf("saved %d, want 100", n)
		}
	})

	bad := []struct{ name, query, body, wantErr string }{
		{"bad json", "", `[{"amount":1,`, "invalid json"},
		{"not an array", "", `{"amount":1,"category":"еда"}`, "invalid json"},
		{"empty array", "", `[]`, "non-empty"},
		{"workers zero", "?workers=0", `[{"amount":1,"category":"еда","date":"2025-09-10"}]`, "workers"},
		{"workers too big", "?workers=1000", `[{"amount":1,"category":"еда","date":"2025-09-10"}]`, "workers"},
		{"workers not a number", "?workers=abc", `[{"amount":1,"category":"еда","date":"2025-09-10"}]`, "workers"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			router, _ := newTestRouter()
			rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk"+tt.query, tt.body)
			checkResponse(t, rec, http.StatusBadRequest)
			checkErrorBody(t, rec, tt.wantErr)
		})
	}

	t.Run("method not allowed", func(t *testing.T) {
		t.Parallel()
		router, _ := newTestRouter()
		rec := doRequest(t, router, http.MethodGet, "/api/transactions/bulk", "")
		checkResponse(t, rec, http.StatusMethodNotAllowed)
	})
}

// slowImportService — импорт «зависает», пока не истечёт ctx, и
// возвращает частичный результат.
type slowImportService struct {
	ledger.Service
}

func (slowImportService) ImportTransactions(ctx context.Context, txs []ledger.Transaction, workers int) (ledger.ImportSummary, error) {
	<-ctx.Done()
	return ledger.ImportSummary{Total: len(txs), Accepted: 1, Errors: []ledger.ImportError{}}, ctx.Err()
}

func TestBulkTimeout(t *testing.T) {
	t.Parallel()
	router := NewRouter(slowImportService{ledger.NewInMemory()}, 50*time.Millisecond)

	body := `[{"amount":1,"category":"еда","date":"2025-09-10"},{"amount":2,"category":"еда","date":"2025-09-10"}]`
	rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk", body)
	checkResponse(t, rec, http.StatusGatewayTimeout)

	resp := decode[BulkTimeoutResponse](t, rec)
	if resp.Error != "request timeout" || resp.Partial.Total != 2 || resp.Partial.Accepted != 1 {
		t.Errorf("response = %+v", resp)
	}
}
