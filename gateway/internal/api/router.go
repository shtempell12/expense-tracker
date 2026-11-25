package api

import "net/http"

func NewRouter() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("POST /transactions", handleCreateTransaction)
	api.HandleFunc("GET /transactions", handleListTransactions)
	api.HandleFunc("/transactions", methodNotAllowed)
	api.HandleFunc("POST /budgets", handleCreateBudget)
	api.HandleFunc("GET /budgets", handleListBudgets)
	api.HandleFunc("/budgets", methodNotAllowed)
	api.HandleFunc("GET /reports/summary", handleReportSummary)
	api.HandleFunc("/", notFound)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", handlePing)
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
