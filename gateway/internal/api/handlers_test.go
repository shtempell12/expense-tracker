package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shtempell12/expense-tracker/ledger"
)

const jsonContentType = "application/json; charset=utf-8"

func doRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func checkResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, wantStatus, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q, want %q", ct, jsonContentType)
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return v
}

func checkErrorBody(t *testing.T, rec *httptest.ResponseRecorder, wantContains string) {
	t.Helper()
	e := decode[ErrorResponse](t, rec)
	if e.Error == "" || !strings.Contains(e.Error, wantContains) {
		t.Errorf("error = %q, want containing %q", e.Error, wantContains)
	}
}

func newTestRouter() (http.Handler, ledger.Service) {
	svc := ledger.NewInMemory()
	return NewRouter(svc, DefaultRequestTimeout), svc
}

func TestPing(t *testing.T) {
	router, _ := newTestRouter()
	rec := doRequest(t, router, http.MethodGet, "/ping", "")
	checkResponse(t, rec, http.StatusOK)
	if got := decode[map[string]string](t, rec)["message"]; got != "pong" {
		t.Errorf("message = %q, want pong", got)
	}
}

func TestBudgetsAPI(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		router, _ := newTestRouter()

		rec := doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
		checkResponse(t, rec, http.StatusCreated)
		b := decode[BudgetResponse](t, rec)
		if b.Category != "еда" || b.Limit != 5000 {
			t.Errorf("created budget = %+v", b)
		}

		rec = doRequest(t, router, http.MethodGet, "/api/budgets", "")
		checkResponse(t, rec, http.StatusOK)
		list := decode[[]BudgetResponse](t, rec)
		if len(list) != 1 || list[0] != b {
			t.Errorf("budgets = %+v, want [%+v]", list, b)
		}
	})

	t.Run("upsert", func(t *testing.T) {
		router, _ := newTestRouter()

		doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":1000}`)
		doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":2000}`)

		list := decode[[]BudgetResponse](t, doRequest(t, router, http.MethodGet, "/api/budgets", ""))
		if len(list) != 1 || list[0].Limit != 2000 {
			t.Errorf("budgets = %+v, want one with limit 2000", list)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		router, _ := newTestRouter()
		rec := doRequest(t, router, http.MethodGet, "/api/budgets", "")
		checkResponse(t, rec, http.StatusOK)
		if body := strings.TrimSpace(rec.Body.String()); body != "[]" {
			t.Errorf("body = %s, want []", body)
		}
	})

	bad := []struct {
		name, body, wantErr string
	}{
		{"bad_json", `{"category":`, "invalid json"},
		{"zero_limit", `{"category":"еда","limit":0}`, "limit must be positive"},
		{"negative_limit", `{"category":"еда","limit":-10}`, "limit must be positive"},
		{"empty_category", `{"category":"","limit":100}`, "category must not be empty"},
		{"unknown_field", `{"category":"еда","limit":100,"foo":1}`, "invalid json"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			router, svc := newTestRouter()

			rec := doRequest(t, router, http.MethodPost, "/api/budgets", tt.body)
			checkResponse(t, rec, http.StatusBadRequest)
			checkErrorBody(t, rec, tt.wantErr)

			if n := len(mustBudgets(t, svc)); n != 0 {
				t.Errorf("budget saved despite error, count = %d", n)
			}
		})
	}
}

func TestTransactionsAPI(t *testing.T) {
	var (
		router http.Handler
		svc    ledger.Service
	)
	setup := func(t *testing.T) {
		t.Helper()
		router, svc = newTestRouter()
		rec := doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
		checkResponse(t, rec, http.StatusCreated)
	}

	t.Run("ok", func(t *testing.T) {
		setup(t)

		rec := doRequest(t, router, http.MethodPost, "/api/transactions",
			`{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}`)
		checkResponse(t, rec, http.StatusCreated)
		created := decode[TransactionResponse](t, rec)
		want := TransactionResponse{ID: 1, Amount: 450, Category: "еда", Description: "ланч", Date: "2025-09-10"}
		if created != want {
			t.Errorf("created = %+v, want %+v", created, want)
		}

		rec = doRequest(t, router, http.MethodGet, "/api/transactions", "")
		checkResponse(t, rec, http.StatusOK)
		list := decode[[]TransactionResponse](t, rec)
		if len(list) != 1 || list[0] != want {
			t.Errorf("transactions = %+v, want [%+v]", list, want)
		}
	})

	t.Run("exceeded", func(t *testing.T) {
		setup(t)

		rec := doRequest(t, router, http.MethodPost, "/api/transactions",
			`{"amount":4000,"category":"еда","date":"2025-09-10"}`)
		checkResponse(t, rec, http.StatusCreated)

		rec = doRequest(t, router, http.MethodPost, "/api/transactions",
			`{"amount":1500,"category":"еда","date":"2025-09-11"}`)
		checkResponse(t, rec, http.StatusConflict)
		if e := decode[ErrorResponse](t, rec); e.Error != "budget exceeded" {
			t.Errorf("error = %q, want %q", e.Error, "budget exceeded")
		}

		if n := len(mustTransactions(t, svc)); n != 1 {
			t.Errorf("transactions count = %d, want 1", n)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		setup(t)
		rec := doRequest(t, router, http.MethodGet, "/api/transactions", "")
		checkResponse(t, rec, http.StatusOK)
		if body := strings.TrimSpace(rec.Body.String()); body != "[]" {
			t.Errorf("body = %s, want []", body)
		}
	})

	bad := []struct {
		name, body, wantErr string
	}{
		{"bad_json", `{"amount": 100,`, "invalid json"},
		{"wrong_type", `{"amount":"сто","category":"еда"}`, "invalid json"},
		{"zero_amount", `{"amount":0,"category":"еда","date":"2025-09-10"}`, "amount must be positive"},
		{"negative_amount", `{"amount":-1,"category":"еда","date":"2025-09-10"}`, "amount must be positive"},
		{"empty_category", `{"amount":10,"category":"","date":"2025-09-10"}`, "category must not be empty"},
		{"bad_date", `{"amount":10,"category":"еда","date":"10.09.2025"}`, "YYYY-MM-DD"},
		{"future_date", `{"amount":10,"category":"еда","date":"2999-01-01"}`, "future"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			setup(t)
			rec := doRequest(t, router, http.MethodPost, "/api/transactions", tt.body)
			checkResponse(t, rec, http.StatusBadRequest)
			checkErrorBody(t, rec, tt.wantErr)
		})
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	router, _ := newTestRouter()

	tests := []struct {
		name, method, path string
		want               int
	}{
		{"unknown path", http.MethodGet, "/unknown", http.StatusNotFound},
		{"unknown api path", http.MethodGet, "/api/unknown", http.StatusNotFound},
		{"delete budgets", http.MethodDelete, "/api/budgets", http.StatusMethodNotAllowed},
		{"put transactions", http.MethodPut, "/api/transactions", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, router, tt.method, tt.path, "")
			checkResponse(t, rec, tt.want)
			checkErrorBody(t, rec, "")
		})
	}
}

func TestCreateTransactionRequestToDomain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		req     CreateTransactionRequest
		wantErr bool
	}{
		{"with date", CreateTransactionRequest{Amount: 1, Category: "еда", Date: "2025-09-10"}, false},
		{"without date", CreateTransactionRequest{Amount: 1, Category: "еда"}, false},
		{"bad date", CreateTransactionRequest{Amount: 1, Category: "еда", Date: "2025/09/10"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tx, err := tt.req.ToDomain()
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && tx.Date.IsZero() {
				t.Error("date is zero")
			}
		})
	}
}

func TestReportSummaryAPI(t *testing.T) {
	router, _ := newTestRouter()

	doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":1000,"category":"еда","date":"2025-09-10"}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":250,"category":"кафе","date":"2025-09-11"}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":999,"category":"еда","date":"2025-10-01"}`)

	t.Run("ok", func(t *testing.T) {
		rec := doRequest(t, router, http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
		checkResponse(t, rec, http.StatusOK)
		rep := decode[ReportResponse](t, rec)
		if rep.Total != 1250 || len(rep.Categories) != 2 {
			t.Fatalf("report = %+v", rep)
		}
		want := CategoryReportResponse{Category: "еда", Spent: 1000, Limit: 5000, Percent: 20}
		if rep.Categories[0] != want {
			t.Errorf("categories[0] = %+v, want %+v", rep.Categories[0], want)
		}
	})

	bad := []struct{ name, query string }{
		{"missing params", ""},
		{"missing to", "?from=2025-09-01"},
		{"bad date", "?from=2025-09-01&to=30.09.2025"},
		{"from after to", "?from=2025-10-01&to=2025-09-01"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, router, http.MethodGet, "/api/reports/summary"+tt.query, "")
			checkResponse(t, rec, http.StatusBadRequest)
			checkErrorBody(t, rec, "")
		})
	}
}

func mustBudgets(t *testing.T, svc ledger.Service) []ledger.Budget {
	t.Helper()
	list, err := svc.ListBudgets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func mustTransactions(t *testing.T, svc ledger.Service) []ledger.Transaction {
	t.Helper()
	list, err := svc.ListTransactions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}
