package api

import (
	"net/http"

	"github.com/shtempell12/expense-tracker/ledger"
)

func NewRouter(svc ledger.Service) http.Handler {
	h := NewHandlers(svc)

	api := http.NewServeMux()
	api.HandleFunc("POST /transactions", h.CreateTransaction)
	api.HandleFunc("GET /transactions", h.ListTransactions)
	api.HandleFunc("/transactions", methodNotAllowed)
	api.HandleFunc("POST /budgets", h.CreateBudget)
	api.HandleFunc("GET /budgets", h.ListBudgets)
	api.HandleFunc("/budgets", methodNotAllowed)
	api.HandleFunc("GET /reports/summary", h.ReportSummary)
	api.HandleFunc("/", notFound)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", h.Ping)
	mux.Handle("/api/", http.StripPrefix("/api", api))
	mux.HandleFunc("/", notFound)

	return Logging(JSONContentType(mux))
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}
