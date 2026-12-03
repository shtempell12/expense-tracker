package api

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

// fakeLedger — упрощённый Ledger для тестов Gateway: хранит всё в памяти
// и повторяет основные правила (валидация, бюджет), чтобы проверить путь
// HTTP → gRPC → HTTP целиком. Настоящая логика тестируется в самом Ledger.
type fakeLedger struct {
	ledgerv1.UnimplementedLedgerServiceServer

	mu      sync.Mutex
	budgets map[string]float64
	txs     []*ledgerv1.Transaction

	err        error         // если задано — любой метод возвращает эту ошибку
	delay      time.Duration // задержка каждого вызова (уважает ctx)
	fromCache  bool          // что вернуть в from_cache отчёта
	hangImport bool          // импорт ждёт дедлайна и отдаёт частичный результат
	lastImport *ledgerv1.ImportTransactionsRequest
	lastCSV    *ledgerv1.ImportTransactionsCSVRequest
}

func newFakeLedger() *fakeLedger {
	return &fakeLedger{budgets: map[string]float64{}}
}

// before — общая часть всех методов: задержка и подменённая ошибка.
func (f *fakeLedger) before(ctx context.Context) error {
	if f.delay > 0 {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case <-time.After(f.delay):
		}
	}
	return f.err
}

func (f *fakeLedger) add(req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	date := req.GetDate()
	if date == "" {
		date = time.Now().Format(dateLayout)
	}
	d, err := time.Parse(dateLayout, date)
	switch {
	case err != nil:
		return nil, status.Errorf(codes.InvalidArgument, "date must be in format YYYY-MM-DD, got %q", req.GetDate())
	case req.GetAmount() <= 0:
		return nil, status.Errorf(codes.InvalidArgument, "transaction: amount must be positive, got %.2f", req.GetAmount())
	case strings.TrimSpace(req.GetCategory()) == "":
		return nil, status.Error(codes.InvalidArgument, "transaction: category must not be empty")
	case d.After(time.Now()):
		return nil, status.Error(codes.InvalidArgument, "transaction: date must not be in the future")
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if limit, ok := f.budgets[req.GetCategory()]; ok {
		spent := 0.0
		for _, t := range f.txs {
			if t.GetCategory() == req.GetCategory() {
				spent += t.GetAmount()
			}
		}
		if spent+req.GetAmount() > limit {
			return nil, status.Error(codes.FailedPrecondition, "budget exceeded")
		}
	}
	tx := &ledgerv1.Transaction{
		Id: int64(len(f.txs) + 1), Amount: req.GetAmount(), Category: req.GetCategory(),
		Description: req.GetDescription(), Date: date,
	}
	f.txs = append(f.txs, tx)
	return tx, nil
}

func (f *fakeLedger) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	return f.add(req)
}

func (f *fakeLedger) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return &ledgerv1.ListTransactionsResponse{Transactions: append([]*ledgerv1.Transaction(nil), f.txs...)}, nil
}

func (f *fakeLedger) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GetCategory()) == "" {
		return nil, status.Error(codes.InvalidArgument, "budget: category must not be empty")
	}
	if req.GetLimit() <= 0 {
		return nil, status.Errorf(codes.InvalidArgument, "budget: limit must be positive, got %.2f", req.GetLimit())
	}
	f.mu.Lock()
	f.budgets[req.GetCategory()] = req.GetLimit()
	f.mu.Unlock()
	return &ledgerv1.Budget{Category: req.GetCategory(), Limit: req.GetLimit()}, nil
}

func (f *fakeLedger) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	resp := &ledgerv1.ListBudgetsResponse{}
	for c, l := range f.budgets {
		resp.Budgets = append(resp.Budgets, &ledgerv1.Budget{Category: c, Limit: l})
	}
	return resp, nil
}

func (f *fakeLedger) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	resp := &ledgerv1.ReportSummaryResponse{From: req.GetFrom(), To: req.GetTo(), Totals: map[string]float64{}, FromCache: f.fromCache}
	for _, t := range f.txs {
		if t.GetDate() >= req.GetFrom() && t.GetDate() <= req.GetTo() {
			resp.Totals[t.GetCategory()] += t.GetAmount()
			resp.Total += t.GetAmount()
		}
	}
	for c, spent := range resp.Totals {
		cr := &ledgerv1.CategoryReport{Category: c, Spent: spent, Limit: f.budgets[c]}
		if cr.Limit > 0 {
			cr.Percent = spent / cr.Limit * 100
		}
		resp.Categories = append(resp.Categories, cr)
	}
	sort.Slice(resp.Categories, func(i, j int) bool { return resp.Categories[i].Spent > resp.Categories[j].Spent })
	return resp, nil
}

func (f *fakeLedger) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	f.mu.Lock()
	f.lastImport = req
	f.mu.Unlock()

	if f.hangImport {
		// как настоящий Ledger: обрываемся чуть раньше дедлайна клиента и
		// кладём частичный результат в details
		dl, _ := ctx.Deadline()
		time.Sleep(time.Until(dl) - 30*time.Millisecond)
		partial := &ledgerv1.ImportTransactionsResponse{Total: int32(len(req.GetTransactions())), Accepted: 1}
		st, _ := status.New(codes.DeadlineExceeded, "request timeout").WithDetails(partial)
		return nil, st.Err()
	}
	if err := f.before(ctx); err != nil {
		return nil, err
	}

	resp := &ledgerv1.ImportTransactionsResponse{Total: int32(len(req.GetTransactions()))}
	for i, item := range req.GetTransactions() {
		if _, err := f.add(item); err != nil {
			resp.Rejected++
			resp.Errors = append(resp.Errors, &ledgerv1.ImportError{Index: int32(i), Error: status.Convert(err).Message()})
			continue
		}
		resp.Accepted++
	}
	return resp, nil
}

func (f *fakeLedger) budgetCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.budgets)
}

func (f *fakeLedger) txCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.txs)
}

// startFake поднимает fakeLedger на bufconn и возвращает настоящего
// gRPC-клиента — Gateway работает с ним так же, как с Ledger в compose.
func startFake(t *testing.T, f *fakeLedger) ledgerv1.LedgerServiceClient {
	t.Helper()
	return startWith(t, func(s *grpc.Server) { ledgerv1.RegisterLedgerServiceServer(s, f) })
}

func startWith(t *testing.T, register func(*grpc.Server)) ledgerv1.LedgerServiceClient {
	t.Helper()
	return ledgerv1.NewLedgerServiceClient(startConn(t, register))
}

// startConn поднимает gRPC-сервер на bufconn и возвращает соединение к нему.
func startConn(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	register(srv)
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		srv.Stop()
	})
	return conn
}

func (f *fakeLedger) ExportTransactionsCSV(ctx context.Context, req *ledgerv1.ExportTransactionsCSVRequest) (*ledgerv1.CSVFile, error) {
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	b.WriteString("id,date,category,amount,description\n")
	n := 0
	for _, t := range f.txs {
		if (req.GetFrom() != "" && t.GetDate() < req.GetFrom()) || (req.GetTo() != "" && t.GetDate() > req.GetTo()) {
			continue
		}
		fmt.Fprintf(&b, "%d,%s,%s,%.2f,%s\n", t.GetId(), t.GetDate(), t.GetCategory(), t.GetAmount(), t.GetDescription())
		n++
	}
	return &ledgerv1.CSVFile{Data: []byte(b.String()), Rows: int32(n)}, nil
}

// ImportTransactionsCSV: упрощённо — строки "date,category,amount".
func (f *fakeLedger) ImportTransactionsCSV(ctx context.Context, req *ledgerv1.ImportTransactionsCSVRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	if f.hangImport {
		dl, _ := ctx.Deadline()
		time.Sleep(time.Until(dl) - 30*time.Millisecond)
		st, _ := status.New(codes.DeadlineExceeded, "request timeout").WithDetails(&ledgerv1.ImportTransactionsResponse{Total: 3, Accepted: 2})
		return nil, st.Err()
	}
	if err := f.before(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.lastCSV = req
	f.mu.Unlock()

	lines := strings.Split(strings.TrimSpace(string(req.GetData())), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "date,category,amount") {
		return nil, status.Error(codes.InvalidArgument, "invalid csv: header must contain columns date, category, amount")
	}
	resp := &ledgerv1.ImportTransactionsResponse{}
	for i, line := range lines[1:] {
		resp.Total++
		p := strings.Split(line, ",")
		amount, _ := strconv.ParseFloat(p[2], 64)
		if _, err := f.add(&ledgerv1.CreateTransactionRequest{Date: p[0], Category: p[1], Amount: amount}); err != nil {
			resp.Rejected++
			resp.Errors = append(resp.Errors, &ledgerv1.ImportError{Index: int32(i + 2), Error: status.Convert(err).Message()})
			continue
		}
		resp.Accepted++
	}
	return resp, nil
}
