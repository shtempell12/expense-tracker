package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

// Ошибки Ledger (коды gRPC) должны превращаться в правильные HTTP-статусы
// на всех эндпоинтах.
func TestGRPCErrorMapping(t *testing.T) {
	t.Parallel()
	codesToHTTP := []struct {
		err     error
		want    int
		wantMsg string
	}{
		{status.Error(codes.InvalidArgument, "transaction: amount must be positive"), http.StatusBadRequest, "amount must be positive"},
		{status.Error(codes.FailedPrecondition, "budget exceeded"), http.StatusConflict, "budget exceeded"},
		{status.Error(codes.Aborted, "budget exceeded"), http.StatusConflict, "budget exceeded"},
		{status.Error(codes.DeadlineExceeded, "request timeout"), http.StatusGatewayTimeout, "request timeout"},
		{status.Error(codes.Internal, "internal error"), http.StatusInternalServerError, "internal error"},
		{status.Error(codes.Unavailable, "connection refused"), http.StatusInternalServerError, "internal error"},
		{status.Error(codes.Unknown, "boom"), http.StatusInternalServerError, "internal error"},
	}
	endpoints := []struct{ method, path, body string }{
		{http.MethodPost, "/api/transactions", `{"amount":1,"category":"еда"}`},
		{http.MethodGet, "/api/transactions", ""},
		{http.MethodPost, "/api/budgets", `{"category":"еда","limit":1}`},
		{http.MethodGet, "/api/budgets", ""},
		{http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", ""},
		{http.MethodPost, "/api/transactions/bulk", `[{"amount":1,"category":"еда"}]`},
	}
	for _, c := range codesToHTTP {
		f := newFakeLedger()
		f.err = c.err
		router := testRouter(t, startFake(t, f), nil, DefaultRequestTimeout)
		for _, e := range endpoints {
			t.Run(status.Code(c.err).String()+" "+e.method+" "+e.path, func(t *testing.T) {
				rec := doRequest(t, router, e.method, e.path, e.body)
				checkResponse(t, rec, c.want)
				if c.want == http.StatusGatewayTimeout && e.path == "/api/transactions/bulk" {
					return // у bulk свой формат 504, проверяется в TestBulkTimeout
				}
				checkErrorBody(t, rec, c.wantMsg)
			})
		}
	}
}

func TestReady(t *testing.T) {
	t.Parallel()
	client := startFake(t, newFakeLedger())
	tests := []struct {
		name  string
		ready ReadyFunc
		want  int
	}{
		{"nil check", nil, http.StatusOK},
		{"ledger ok", func(context.Context) error { return nil }, http.StatusOK},
		{"ledger down", func(context.Context) error { return errors.New("ledger localhost:50051: connection refused") }, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, testRouter(t, client, tt.ready, DefaultRequestTimeout), http.MethodGet, "/ready", "")
			checkResponse(t, rec, tt.want)
			resp := decode[ReadyResponse](t, rec)
			if (tt.want == http.StatusOK) != (resp.Status == "ready") {
				t.Errorf("response = %+v", resp)
			}
		})
	}
}

func TestReportCacheHeader(t *testing.T) {
	t.Parallel()
	for _, fromCache := range []bool{false, true} {
		f := newFakeLedger()
		f.fromCache = fromCache
		router := testRouter(t, startFake(t, f), nil, DefaultRequestTimeout)
		rec := doRequest(t, router, http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
		checkResponse(t, rec, http.StatusOK)
		want := map[bool]string{false: "MISS", true: "HIT"}[fromCache]
		if got := rec.Header().Get("X-Cache"); got != want {
			t.Errorf("from_cache=%v: X-Cache = %q, want %q", fromCache, got, want)
		}
	}
}

// deadlineSpy запоминает, сколько времени оставалось до дедлайна на
// стороне Ledger.
type deadlineSpy struct {
	ledgerv1.UnimplementedLedgerServiceServer
	got chan time.Duration
}

func (d *deadlineSpy) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	dl, ok := ctx.Deadline()
	if !ok {
		d.got <- 0
	} else {
		d.got <- time.Until(dl)
	}
	return &ledgerv1.ListTransactionsResponse{}, nil
}

func startFakeServer(t *testing.T, srv ledgerv1.LedgerServiceServer) ledgerv1.LedgerServiceClient {
	t.Helper()
	return startWith(t, func(s *grpc.Server) { ledgerv1.RegisterLedgerServiceServer(s, srv) })
}
