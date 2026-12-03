package api

import (
	"net/http"
	"time"

	authv1 "github.com/shtempell12/expense-tracker/gateway/auth/v1"
	"github.com/shtempell12/expense-tracker/gateway/internal/auth"
	"github.com/shtempell12/expense-tracker/gateway/internal/docs"
	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

// TokenVerifier проверяет JWT (реализация — auth.Verifier).
type TokenVerifier interface {
	Verify(token string) (auth.Claims, error)
}

type Config struct {
	Ledger ledgerv1.LedgerServiceClient
	Auth   authv1.AuthServiceClient
	// Tokens — проверка JWT. nil — все защищённые эндпоинты отвечают 401.
	Tokens TokenVerifier
	// Ready — проверка для /ready (nil — всегда готов).
	Ready ReadyFunc
	// Timeout — таймаут на каждый API-запрос (0 — DefaultRequestTimeout).
	Timeout time.Duration
}

// NewRouter собирает маршруты:
//
//	/ping, /ready, /docs                  — без авторизации
//	/api/auth/register, /api/auth/login   — без авторизации
//	/api/...                              — только с Authorization: Bearer <JWT>
func NewRouter(cfg Config) http.Handler {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	h := NewHandlers(cfg.Ledger, cfg.Ready)
	ah := &AuthHandlers{auth: cfg.Auth}

	protected := http.NewServeMux()
	protected.HandleFunc("POST /transactions", h.CreateTransaction)
	protected.HandleFunc("GET /transactions", h.ListTransactions)
	protected.HandleFunc("/transactions", methodNotAllowed)
	protected.HandleFunc("POST /transactions/bulk", h.BulkCreateTransactions)
	protected.HandleFunc("/transactions/bulk", methodNotAllowed)
	protected.HandleFunc("GET /transactions/export.csv", h.ExportCSV)
	protected.HandleFunc("/transactions/export.csv", methodNotAllowed)
	protected.HandleFunc("POST /transactions/import.csv", h.ImportCSV)
	protected.HandleFunc("/transactions/import.csv", methodNotAllowed)
	protected.HandleFunc("POST /budgets", h.CreateBudget)
	protected.HandleFunc("GET /budgets", h.ListBudgets)
	protected.HandleFunc("/budgets", methodNotAllowed)
	protected.HandleFunc("GET /reports/summary", h.ReportSummary)
	protected.HandleFunc("/", notFound)

	api := http.NewServeMux()
	api.HandleFunc("POST /auth/register", ah.Register)
	api.HandleFunc("/auth/register", methodNotAllowed)
	api.HandleFunc("POST /auth/login", ah.Login)
	api.HandleFunc("/auth/login", methodNotAllowed)
	api.Handle("/", RequireAuth(cfg.Tokens)(protected))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", h.Ping)
	mux.HandleFunc("GET /ready", h.Ready)
	mux.HandleFunc("GET /docs", docs.UI)
	mux.HandleFunc("GET /docs/openapi.yaml", docs.SpecHandler)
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
