package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

// Handlers — HTTP-обработчики. Вся логика — в сервисе Ledger,
// который передаётся через конструктор.
type Handlers struct {
	svc ledger.Service
}

func NewHandlers(svc ledger.Service) *Handlers {
	return &Handlers{svc: svc}
}

func (h *Handlers) Ping(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"message": "pong"})
}

func (h *Handlers) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := req.ToDomain()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := tx.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.svc.AddTransaction(r.Context(), tx)
	if err != nil {
		writeServiceError(w, r, "add transaction", err)
		return
	}

	writeJSON(w, http.StatusCreated, NewTransactionResponse(created))
}

func (h *Handlers) ListTransactions(w http.ResponseWriter, r *http.Request) {
	txs, err := h.svc.ListTransactions(r.Context())
	if err != nil {
		writeServiceError(w, r, "list transactions", err)
		return
	}
	resp := make([]TransactionResponse, 0, len(txs))
	for _, t := range txs {
		resp = append(resp, NewTransactionResponse(t))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handlers) CreateBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	b := req.ToDomain()
	if err := b.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := h.svc.SetBudget(r.Context(), b)
	if err != nil {
		writeServiceError(w, r, "set budget", err)
		return
	}

	writeJSON(w, http.StatusCreated, NewBudgetResponse(saved))
}

func (h *Handlers) ListBudgets(w http.ResponseWriter, r *http.Request) {
	budgets, err := h.svc.ListBudgets(r.Context())
	if err != nil {
		writeServiceError(w, r, "list budgets", err)
		return
	}
	resp := make([]BudgetResponse, 0, len(budgets))
	for _, b := range budgets {
		resp = append(resp, NewBudgetResponse(b))
	}
	writeJSON(w, http.StatusOK, resp)
}

// ReportSummary — GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD.
func (h *Handlers) ReportSummary(w http.ResponseWriter, r *http.Request) {
	from, to, err := parsePeriod(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rep, err := h.svc.GetReportSummary(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, r, "report summary", err)
		return
	}

	if rep.FromCache {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	writeJSON(w, http.StatusOK, NewReportResponse(rep))
}

// parsePeriod проверяет даты from и to (YYYY-MM-DD) и что from <= to.
func parsePeriod(from, to string) (string, string, error) {
	if from == "" || to == "" {
		return "", "", errors.New("query parameters from and to are required (YYYY-MM-DD)")
	}
	f, err := time.Parse(dateLayout, from)
	if err != nil {
		return "", "", fmt.Errorf("from must be in format YYYY-MM-DD, got %q", from)
	}
	t, err := time.Parse(dateLayout, to)
	if err != nil {
		return "", "", fmt.Errorf("to must be in format YYYY-MM-DD, got %q", to)
	}
	if t.Before(f) {
		return "", "", errors.New("from must not be after to")
	}
	return from, to, nil
}

// writeServiceError переводит ошибку сервиса в HTTP-ответ:
// таймаут или отмена → 504, превышение бюджета → 409,
// неверный период → 400, остальное → 500.
func writeServiceError(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		writeTimeout(w, r, err)
	case errors.Is(err, ledger.ErrBudgetExceeded):
		writeError(w, http.StatusConflict, ledger.ErrBudgetExceeded.Error())
	case errors.Is(err, ledger.ErrInvalidPeriod):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("%s: %v", op, err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// writeTimeout — единый ответ при таймауте или отмене запроса.
func writeTimeout(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: request aborted: %v", r.Method, r.URL.Path, err)
	writeError(w, http.StatusGatewayTimeout, "request timeout")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid json: " + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
