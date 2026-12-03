package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/shtempell12/expense-tracker/ledger/internal/app"
	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
	"github.com/shtempell12/expense-tracker/ledger/internal/service"
	ledgerv1 "github.com/shtempell12/expense-tracker/ledger/ledger/v1"
)

// startServer поднимает gRPC-сервер в памяти (bufconn) и возвращает клиента.
func startServer(t *testing.T, svc service.Service) ledgerv1.LedgerServiceClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(srv, New(svc))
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
	return ledgerv1.NewLedgerServiceClient(conn)
}

func wantCode(t *testing.T, err error, want codes.Code, msgPart string) {
	t.Helper()
	st, _ := status.FromError(err)
	if st.Code() != want {
		t.Fatalf("code = %s (%v), want %s", st.Code(), err, want)
	}
	if !strings.Contains(st.Message(), msgPart) {
		t.Errorf("message = %q, want containing %q", st.Message(), msgPart)
	}
}

func TestBudgets(t *testing.T) {
	t.Parallel()
	c := startServer(t, app.NewInMemory())
	ctx := context.Background()

	b, err := c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 5000})
	if err != nil || b.GetCategory() != "еда" || b.GetLimit() != 5000 {
		t.Fatalf("SetBudget = %v, %v", b, err)
	}
	list, err := c.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil || len(list.GetBudgets()) != 1 {
		t.Fatalf("ListBudgets = %v, %v", list, err)
	}

	_, err = c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 0})
	wantCode(t, err, codes.InvalidArgument, "limit must be positive")
	_, err = c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: " ", Limit: 10})
	wantCode(t, err, codes.InvalidArgument, "category must not be empty")
}

func TestTransactions(t *testing.T) {
	t.Parallel()
	c := startServer(t, app.NewInMemory())
	ctx := context.Background()
	if _, err := c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 1000}); err != nil {
		t.Fatal(err)
	}

	tx, err := c.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 450, Category: "еда", Description: "ланч", Date: "2025-09-10"})
	if err != nil {
		t.Fatal(err)
	}
	if tx.GetId() != 1 || tx.GetAmount() != 450 || tx.GetDate() != "2025-09-10" || tx.GetDescription() != "ланч" {
		t.Errorf("created = %v", tx)
	}

	// без даты — сегодня
	tx, err = c.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 1, Category: "кафе"})
	if err != nil || tx.GetDate() != time.Now().Format(dateLayout) {
		t.Errorf("no date: %v, %v", tx, err)
	}

	bad := []struct {
		name string
		req  *ledgerv1.CreateTransactionRequest
		code codes.Code
		msg  string
	}{
		{"zero amount", &ledgerv1.CreateTransactionRequest{Amount: 0, Category: "еда", Date: "2025-09-10"}, codes.InvalidArgument, "amount must be positive"},
		{"empty category", &ledgerv1.CreateTransactionRequest{Amount: 1, Date: "2025-09-10"}, codes.InvalidArgument, "category must not be empty"},
		{"bad date", &ledgerv1.CreateTransactionRequest{Amount: 1, Category: "еда", Date: "10.09.2025"}, codes.InvalidArgument, "YYYY-MM-DD"},
		{"future", &ledgerv1.CreateTransactionRequest{Amount: 1, Category: "еда", Date: "2999-01-01"}, codes.InvalidArgument, "future"},
		{"budget exceeded", &ledgerv1.CreateTransactionRequest{Amount: 600, Category: "еда", Date: "2025-09-11"}, codes.FailedPrecondition, "budget exceeded"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.AddTransaction(ctx, tt.req)
			wantCode(t, err, tt.code, tt.msg)
		})
	}

	list, err := c.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil || len(list.GetTransactions()) != 2 {
		t.Errorf("ListTransactions = %v, %v", list, err)
	}
}

func TestReportSummary(t *testing.T) {
	t.Parallel()
	c := startServer(t, app.NewInMemory())
	ctx := context.Background()
	c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 5000})
	c.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 1000, Category: "еда", Date: "2025-09-10"})
	c.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 250, Category: "кафе", Date: "2025-09-11"})
	c.AddTransaction(ctx, &ledgerv1.CreateTransactionRequest{Amount: 999, Category: "еда", Date: "2025-10-01"})

	rep, err := c.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2025-09-01", To: "2025-09-30"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.GetTotal() != 1250 || rep.GetTotals()["еда"] != 1000 || rep.GetTotals()["кафе"] != 250 || len(rep.GetTotals()) != 2 {
		t.Errorf("report = %v", rep)
	}
	if c0 := rep.GetCategories()[0]; c0.GetCategory() != "еда" || c0.GetLimit() != 5000 || c0.GetPercent() != 20 {
		t.Errorf("categories[0] = %v", c0)
	}

	_, err = c.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: "2025-10-01", To: "2025-09-01"})
	wantCode(t, err, codes.InvalidArgument, "invalid period")
}

func TestImportTransactions(t *testing.T) {
	t.Parallel()
	c := startServer(t, app.NewInMemory())
	ctx := context.Background()
	c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 1000})

	resp, err := c.ImportTransactions(ctx, &ledgerv1.ImportTransactionsRequest{
		Workers: 3,
		Transactions: []*ledgerv1.CreateTransactionRequest{
			{Amount: 450, Category: "еда", Date: "2025-09-10"},
			{Amount: 0, Category: "еда", Date: "2025-09-10"},
			{Amount: 100, Category: "кафе", Date: "10.09.2025"},
			{Amount: 600, Category: "еда", Date: "2025-09-11"},
			{Amount: 300, Category: "транспорт", Date: "2025-09-12"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetTotal() != 5 || resp.GetAccepted() != 2 || resp.GetRejected() != 3 {
		t.Fatalf("summary = %v", resp)
	}
	wantIdx := []int32{1, 2, 3}
	wantErr := []string{"amount must be positive", "YYYY-MM-DD", "budget exceeded"}
	for i, e := range resp.GetErrors() {
		if e.GetIndex() != wantIdx[i] || !strings.Contains(e.GetError(), wantErr[i]) {
			t.Errorf("errors[%d] = %v, want %d %q", i, e, wantIdx[i], wantErr[i])
		}
	}

	for _, w := range []int32{-1, 33} {
		_, err := c.ImportTransactions(ctx, &ledgerv1.ImportTransactionsRequest{Workers: w})
		wantCode(t, err, codes.InvalidArgument, "workers")
	}
}

// hangingImport — импорт ждёт отмены ctx и возвращает частичный результат.
type hangingImport struct {
	service.Service
}

func (hangingImport) ImportTransactions(ctx context.Context, txs []domain.Transaction, _ int) (domain.ImportSummary, error) {
	<-ctx.Done()
	return domain.ImportSummary{Total: len(txs), Accepted: 1, Errors: []domain.ImportError{}}, ctx.Err()
}

func TestImportTimeoutReturnsPartial(t *testing.T) {
	t.Parallel()
	c := startServer(t, hangingImport{app.NewInMemory()})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	_, err := c.ImportTransactions(ctx, &ledgerv1.ImportTransactionsRequest{
		Transactions: []*ledgerv1.CreateTransactionRequest{
			{Amount: 1, Category: "еда", Date: "2025-09-10"},
			{Amount: 1, Category: "еда", Date: "2025-09-10"},
		},
	})
	st, _ := status.FromError(err)
	if st.Code() != codes.DeadlineExceeded {
		t.Fatalf("code = %s, want DeadlineExceeded", st.Code())
	}
	var partial *ledgerv1.ImportTransactionsResponse
	for _, d := range st.Details() {
		if p, ok := d.(*ledgerv1.ImportTransactionsResponse); ok {
			partial = p
		}
	}
	if partial == nil || partial.GetTotal() != 2 || partial.GetAccepted() != 1 {
		t.Errorf("partial = %v", partial)
	}
}

func TestToStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want codes.Code
	}{
		{fmt.Errorf("tx: %w", domain.ErrInvalidAmount), codes.InvalidArgument},
		{fmt.Errorf("%w: bad", domain.ErrInvalidPeriod), codes.InvalidArgument},
		{domain.ErrBudgetExceeded, codes.FailedPrecondition},
		{fmt.Errorf("query: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
		{context.Canceled, codes.Canceled},
		{errors.New("connection refused"), codes.Internal},
	}
	for _, tt := range tests {
		if got := status.Code(toStatus("test", tt.err)); got != tt.want {
			t.Errorf("toStatus(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
	// внутренние подробности наружу не уходят
	if msg := status.Convert(toStatus("test", errors.New("password=secret"))).Message(); msg != "internal error" {
		t.Errorf("internal message = %q", msg)
	}
}

func TestCSV(t *testing.T) {
	t.Parallel()
	c := startServer(t, app.NewInMemory())
	ctx := context.Background()
	c.SetBudget(ctx, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 500})

	resp, err := c.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{
		Data: []byte("date;category;amount;description\n10.09.2025;еда;300;обед\n2025-09-11;кафе;abc;\n2025-09-12;еда;300;\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetTotal() != 3 || resp.GetAccepted() != 1 || len(resp.GetErrors()) != 2 ||
		resp.GetErrors()[0].GetIndex() != 3 || resp.GetErrors()[1].GetIndex() != 4 {
		t.Errorf("import = %v", resp)
	}

	file, err := c.ExportTransactionsCSV(ctx, &ledgerv1.ExportTransactionsCSVRequest{From: "2025-09-01", To: "2025-09-30"})
	if err != nil {
		t.Fatal(err)
	}
	if file.GetRows() != 1 || !strings.Contains(string(file.GetData()), "2025-09-10,еда,300.00,обед") {
		t.Errorf("export = %d rows, %q", file.GetRows(), file.GetData())
	}

	_, err = c.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{Data: []byte("a,b\n1,2\n")})
	wantCode(t, err, codes.InvalidArgument, "invalid csv")
	_, err = c.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{Data: []byte("x"), Workers: 99})
	wantCode(t, err, codes.InvalidArgument, "workers")
	_, err = c.ExportTransactionsCSV(ctx, &ledgerv1.ExportTransactionsCSVRequest{From: "2025-10-01", To: "2025-09-01"})
	wantCode(t, err, codes.InvalidArgument, "invalid period")
}

func (hangingImport) ImportTransactionsCSV(ctx context.Context, _ io.Reader, _ int) (domain.ImportSummary, error) {
	<-ctx.Done()
	return domain.ImportSummary{Total: 5, Accepted: 2, Errors: []domain.ImportError{}}, ctx.Err()
}

func TestImportCSVTimeoutReturnsPartial(t *testing.T) {
	t.Parallel()
	c := startServer(t, hangingImport{app.NewInMemory()})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := c.ImportTransactionsCSV(ctx, &ledgerv1.ImportTransactionsCSVRequest{Data: []byte("date,category,amount\n")})
	st, _ := status.FromError(err)
	if st.Code() != codes.DeadlineExceeded || len(st.Details()) != 1 {
		t.Fatalf("status = %v, details %v", st.Code(), st.Details())
	}
	if p := st.Details()[0].(*ledgerv1.ImportTransactionsResponse); p.GetAccepted() != 2 {
		t.Errorf("partial = %v", p)
	}
}
