package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

// ReadyFunc проверяет, готов ли Gateway обслуживать запросы
// (Ledger доступен, сервис не останавливается).
type ReadyFunc func(ctx context.Context) error

const readyTimeout = time.Second

// Handlers — HTTP-обработчики. Бизнес-логики здесь нет: каждый запрос
// превращается в gRPC-вызов Ledger.
type Handlers struct {
	ledger ledgerv1.LedgerServiceClient
	ready  ReadyFunc
}

func NewHandlers(client ledgerv1.LedgerServiceClient, ready ReadyFunc) *Handlers {
	return &Handlers{ledger: client, ready: ready}
}

func (h *Handlers) Ping(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"message": "pong"})
}

// Ready — GET /ready: 200, если Ledger отвечает на health check,
// иначе 503. /ping только показывает, что процесс жив.
func (h *Handlers) Ready(w http.ResponseWriter, r *http.Request) {
	if h.ready != nil {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := h.ready(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, ReadyResponse{Status: "not ready", Error: err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, ReadyResponse{Status: "ready"})
}

func (h *Handlers) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := h.ledger.AddTransaction(r.Context(), req.ToProto())
	if err != nil {
		writeGRPCError(w, r, "add transaction", err)
		return
	}
	writeJSON(w, http.StatusCreated, NewTransactionResponse(created))
}

func (h *Handlers) ListTransactions(w http.ResponseWriter, r *http.Request) {
	list, err := h.ledger.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeGRPCError(w, r, "list transactions", err)
		return
	}
	resp := make([]TransactionResponse, 0, len(list.GetTransactions()))
	for _, t := range list.GetTransactions() {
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
	saved, err := h.ledger.SetBudget(r.Context(), req.ToProto())
	if err != nil {
		writeGRPCError(w, r, "set budget", err)
		return
	}
	writeJSON(w, http.StatusCreated, NewBudgetResponse(saved))
}

func (h *Handlers) ListBudgets(w http.ResponseWriter, r *http.Request) {
	list, err := h.ledger.ListBudgets(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeGRPCError(w, r, "list budgets", err)
		return
	}
	resp := make([]BudgetResponse, 0, len(list.GetBudgets()))
	for _, b := range list.GetBudgets() {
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

	rep, err := h.ledger.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		writeGRPCError(w, r, "report summary", err)
		return
	}

	if rep.GetFromCache() {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	writeJSON(w, http.StatusOK, NewReportResponse(rep))
}

// parsePeriod проверяет даты from и to (YYYY-MM-DD) и что from <= to.
// Ledger проверяет то же самое, но так плохой запрос не уходит дальше.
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

// httpStatus — HTTP-статус для кода gRPC.
func httpStatus(code codes.Code) int {
	switch code {
	case codes.InvalidArgument:
		return http.StatusBadRequest
	case codes.FailedPrecondition, codes.Aborted, codes.AlreadyExists:
		return http.StatusConflict
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.DeadlineExceeded, codes.Canceled:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

// writeGRPCError переводит ошибку gRPC-вызова в HTTP-ответ:
// InvalidArgument → 400, Unauthenticated → 401,
// FailedPrecondition/Aborted/AlreadyExists → 409,
// DeadlineExceeded (и отмена) → 504, остальное → 500.
func writeGRPCError(w http.ResponseWriter, r *http.Request, op string, err error) {
	st := status.Convert(err)
	code := httpStatus(st.Code())
	switch code {
	case http.StatusGatewayTimeout:
		writeTimeout(w, r, err)
	case http.StatusInternalServerError:
		log.Printf("%s: ledger error: %v", op, err)
		writeError(w, code, "internal error")
	default:
		writeError(w, code, st.Message())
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
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // не превращать <, >, & в \u003c и т.п.
	if err := enc.Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
