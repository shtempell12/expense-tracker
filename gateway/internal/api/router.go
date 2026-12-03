package api

import (
	"net/http"
	"time"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

// NewRouter собирает маршруты. client — gRPC-клиент Ledger, ready — проверка
// готовности для /ready (nil — всегда готов), timeout — таймаут на каждый
// API-запрос (0 — DefaultRequestTimeout).
func NewRouter(client ledgerv1.LedgerServiceClient, ready ReadyFunc, timeout time.Duration) http.Handler {
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	h := NewHandlers(client, ready)

	api := http.NewServeMux()
	api.HandleFunc("POST /transactions", h.CreateTransaction)
	api.HandleFunc("GET /transactions", h.ListTransactions)
	api.HandleFunc("/transactions", methodNotAllowed)
	api.HandleFunc("POST /transactions/bulk", h.BulkCreateTransactions)
	api.HandleFunc("/transactions/bulk", methodNotAllowed)
	api.HandleFunc("GET /transactions/export.csv", h.ExportCSV)
	api.HandleFunc("/transactions/export.csv", methodNotAllowed)
	api.HandleFunc("POST /transactions/import.csv", h.ImportCSV)
	api.HandleFunc("/transactions/import.csv", methodNotAllowed)
	api.HandleFunc("POST /budgets", h.CreateBudget)
	api.HandleFunc("GET /budgets", h.ListBudgets)
	api.HandleFunc("/budgets", methodNotAllowed)
	api.HandleFunc("GET /reports/summary", h.ReportSummary)
	api.HandleFunc("/", notFound)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", h.Ping)
	mux.HandleFunc("GET /ready", h.Ready)
	mux.Handle("/api/", http.StripPrefix("/api", Timeout(timeout)(api)))
	mux.HandleFunc("/", notFound)

	return Logging(JSONContentType(mux))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}
