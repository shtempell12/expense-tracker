package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBulkCreateTransactions(t *testing.T) {
	t.Parallel()

	t.Run("mixed", func(t *testing.T) {
		t.Parallel()
		router, svc := newTestRouter(t)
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
		if n := svc.txCount(); n != 2 {
			t.Errorf("saved %d transactions, want 2", n)
		}
		// в gRPC-запрос ушли все 5 элементов и число воркеров
		if req := svc.lastImport; len(req.GetTransactions()) != 5 || req.GetWorkers() != 3 ||
			req.GetTransactions()[0].GetDescription() != "ланч" {
			t.Errorf("grpc request = %v", req)
		}
	})

	t.Run("all accepted, default workers", func(t *testing.T) {
		t.Parallel()
		router, svc := newTestRouter(t)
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
		if svc.lastImport.GetWorkers() != 0 {
			t.Errorf("workers = %d, want 0 (ledger default)", svc.lastImport.GetWorkers())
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
			router, svc := newTestRouter(t)
			rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk"+tt.query, tt.body)
			checkResponse(t, rec, http.StatusBadRequest)
			checkErrorBody(t, rec, tt.wantErr)
			if svc.lastImport != nil {
				t.Error("bad request must not reach ledger")
			}
		})
	}

	t.Run("method not allowed", func(t *testing.T) {
		t.Parallel()
		router, _ := newTestRouter(t)
		rec := doRequest(t, router, http.MethodGet, "/api/transactions/bulk", "")
		checkResponse(t, rec, http.StatusMethodNotAllowed)
	})
}

func TestBulkTimeout(t *testing.T) {
	t.Parallel()
	body := `[{"amount":1,"category":"еда","date":"2025-09-10"},{"amount":2,"category":"еда","date":"2025-09-10"}]`

	t.Run("partial from ledger", func(t *testing.T) {
		t.Parallel()
		f := newFakeLedger()
		f.hangImport = true
		router := testRouter(t, startFake(t, f), nil, 300*time.Millisecond)

		rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk", body)
		checkResponse(t, rec, http.StatusGatewayTimeout)
		resp := decode[BulkTimeoutResponse](t, rec)
		if resp.Error != "request timeout" || resp.Partial.Total != 2 || resp.Partial.Accepted != 1 {
			t.Errorf("response = %+v", resp)
		}
	})

	t.Run("no details", func(t *testing.T) {
		t.Parallel()
		f := newFakeLedger()
		f.delay = 5 * time.Second
		router := testRouter(t, startFake(t, f), nil, 50*time.Millisecond)

		rec := doRequest(t, router, http.MethodPost, "/api/transactions/bulk", body)
		checkResponse(t, rec, http.StatusGatewayTimeout)
		resp := decode[BulkTimeoutResponse](t, rec)
		if resp.Partial.Total != 2 || resp.Partial.Accepted != 0 {
			t.Errorf("response = %+v", resp)
		}
	})
}
