// Package grpcserver — gRPC-обёртка над слоем сервиса Ledger.
// Переводит protobuf-сообщения в доменные типы и обратно, а доменные
// ошибки — в gRPC-статусы. Бизнес-логики здесь нет.
package grpcserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
	"github.com/shtempell12/expense-tracker/ledger/internal/service"
	ledgerv1 "github.com/shtempell12/expense-tracker/ledger/ledger/v1"
)

const dateLayout = "2006-01-02"

// importMargin — насколько раньше дедлайна клиента прерываем импорт,
// чтобы успеть отправить частичный результат до того, как клиент сам
// оборвёт вызов.
const importMargin = 50 * time.Millisecond

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	svc service.Service
}

func New(svc service.Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	tx, err := transactionFromProto(req)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	created, err := s.svc.AddTransaction(ctx, tx)
	if err != nil {
		return nil, toStatus("add transaction", err)
	}
	return transactionToProto(created), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	txs, err := s.svc.ListTransactions(ctx)
	if err != nil {
		return nil, toStatus("list transactions", err)
	}
	resp := &ledgerv1.ListTransactionsResponse{Transactions: make([]*ledgerv1.Transaction, 0, len(txs))}
	for _, t := range txs {
		resp.Transactions = append(resp.Transactions, transactionToProto(t))
	}
	return resp, nil
}

func (s *Server) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	saved, err := s.svc.SetBudget(ctx, domain.Budget{Category: req.GetCategory(), Limit: req.GetLimit()})
	if err != nil {
		return nil, toStatus("set budget", err)
	}
	return &ledgerv1.Budget{Category: saved.Category, Limit: saved.Limit}, nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.svc.ListBudgets(ctx)
	if err != nil {
		return nil, toStatus("list budgets", err)
	}
	resp := &ledgerv1.ListBudgetsResponse{Budgets: make([]*ledgerv1.Budget, 0, len(budgets))}
	for _, b := range budgets {
		resp.Budgets = append(resp.Budgets, &ledgerv1.Budget{Category: b.Category, Limit: b.Limit})
	}
	return resp, nil
}

func (s *Server) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	rep, err := s.svc.GetReportSummary(ctx, req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, toStatus("report summary", err)
	}
	resp := &ledgerv1.ReportSummaryResponse{
		Totals:     make(map[string]float64, len(rep.Categories)),
		From:       rep.From,
		To:         rep.To,
		Total:      rep.Total,
		Categories: make([]*ledgerv1.CategoryReport, 0, len(rep.Categories)),
		FromCache:  rep.FromCache,
	}
	for _, c := range rep.Categories {
		resp.Totals[c.Category] = c.Spent
		resp.Categories = append(resp.Categories, &ledgerv1.CategoryReport{
			Category: c.Category, Spent: c.Spent, Limit: c.Limit, Percent: c.Percent,
		})
	}
	return resp, nil
}

// ImportTransactions — пакетный импорт через worker-pool сервиса.
// Элементы с неверной датой отклоняются сразу, остальные уходят в сервис;
// индексы ошибок в ответе — индексы во входном массиве.
func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	workers, err := checkWorkers(req.GetWorkers())
	if err != nil {
		return nil, err
	}

	items := req.GetTransactions()
	txs := make([]domain.Transaction, 0, len(items))
	indexes := make([]int, 0, len(items)) // indexes[i] — индекс txs[i] во входном массиве
	var parseErrs []*ledgerv1.ImportError
	for i, item := range items {
		tx, err := transactionFromProto(item)
		if err != nil {
			parseErrs = append(parseErrs, &ledgerv1.ImportError{Index: int32(i), Error: err.Error()})
			continue
		}
		txs = append(txs, tx)
		indexes = append(indexes, i)
	}

	ctx, cancel := withImportMargin(ctx)
	defer cancel()

	sum, err := s.svc.ImportTransactions(ctx, txs, workers)
	resp := mergeImport(len(items), sum, indexes, parseErrs)
	if err != nil {
		return nil, importStatus("import", err, resp)
	}
	return resp, nil
}

func (s *Server) ExportTransactionsCSV(ctx context.Context, req *ledgerv1.ExportTransactionsCSVRequest) (*ledgerv1.CSVFile, error) {
	var buf bytes.Buffer
	n, err := s.svc.ExportTransactionsCSV(ctx, req.GetFrom(), req.GetTo(), &buf)
	if err != nil {
		return nil, toStatus("export csv", err)
	}
	return &ledgerv1.CSVFile{Data: buf.Bytes(), Rows: int32(n)}, nil
}

// ImportTransactionsCSV — импорт CSV-файла. При таймауте, как и в
// ImportTransactions, частичный результат уходит в details статуса.
func (s *Server) ImportTransactionsCSV(ctx context.Context, req *ledgerv1.ImportTransactionsCSVRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	workers, err := checkWorkers(req.GetWorkers())
	if err != nil {
		return nil, err
	}
	ctx, cancel := withImportMargin(ctx)
	defer cancel()

	sum, err := s.svc.ImportTransactionsCSV(ctx, bytes.NewReader(req.GetData()), workers)
	resp := summaryToProto(sum)
	if err != nil {
		return nil, importStatus("import csv", err, resp)
	}
	return resp, nil
}

func checkWorkers(w int32) (int, error) {
	workers := int(w)
	if workers == 0 {
		workers = service.DefaultImportWorkers
	}
	if workers < 1 || workers > service.MaxImportWorkers {
		return 0, status.Errorf(codes.InvalidArgument, "workers must be a number from 1 to %d, got %d", service.MaxImportWorkers, workers)
	}
	return workers, nil
}

// withImportMargin сокращает дедлайн на importMargin, чтобы успеть вернуть
// частичный результат до того, как клиент сам оборвёт вызов.
func withImportMargin(ctx context.Context) (context.Context, context.CancelFunc) {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) > 2*importMargin {
		return context.WithDeadline(ctx, dl.Add(-importMargin))
	}
	return ctx, func() {}
}

// importStatus — статус ошибки импорта; при таймауте/отмене в details
// кладётся частичный результат.
func importStatus(op string, err error, partial *ledgerv1.ImportTransactionsResponse) error {
	st := status.Convert(toStatus(op, err))
	if st.Code() == codes.DeadlineExceeded || st.Code() == codes.Canceled {
		log.Printf("%s aborted: %v (accepted %d of %d)", op, err, partial.Accepted, partial.Total)
		if withDetails, derr := st.WithDetails(partial); derr == nil {
			return withDetails.Err()
		}
	}
	return st.Err()
}

func summaryToProto(sum domain.ImportSummary) *ledgerv1.ImportTransactionsResponse {
	resp := &ledgerv1.ImportTransactionsResponse{
		Total:    int32(sum.Total),
		Accepted: int32(sum.Accepted),
		Rejected: int32(sum.Rejected),
		Errors:   make([]*ledgerv1.ImportError, 0, len(sum.Errors)),
	}
	for _, e := range sum.Errors {
		resp.Errors = append(resp.Errors, &ledgerv1.ImportError{Index: int32(e.Index), Error: e.Error})
	}
	return resp
}

func mergeImport(total int, sum domain.ImportSummary, indexes []int, parseErrs []*ledgerv1.ImportError) *ledgerv1.ImportTransactionsResponse {
	errs := make([]*ledgerv1.ImportError, 0, len(parseErrs)+len(sum.Errors))
	errs = append(errs, parseErrs...)
	for _, e := range sum.Errors {
		errs = append(errs, &ledgerv1.ImportError{Index: int32(indexes[e.Index]), Error: e.Error})
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Index < errs[j].Index })
	return &ledgerv1.ImportTransactionsResponse{
		Total:    int32(total),
		Accepted: int32(sum.Accepted),
		Rejected: int32(sum.Rejected + len(parseErrs)),
		Errors:   errs,
	}
}

// transactionFromProto: пустая дата — сегодня, иначе YYYY-MM-DD.
func transactionFromProto(req *ledgerv1.CreateTransactionRequest) (domain.Transaction, error) {
	date := time.Now()
	if req.GetDate() != "" {
		d, err := time.Parse(dateLayout, req.GetDate())
		if err != nil {
			return domain.Transaction{}, fmt.Errorf("date must be in format YYYY-MM-DD, got %q", req.GetDate())
		}
		date = d
	}
	return domain.Transaction{
		Amount:      req.GetAmount(),
		Category:    req.GetCategory(),
		Description: req.GetDescription(),
		Date:        date,
	}, nil
}

func transactionToProto(t domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id:          int64(t.ID),
		Amount:      t.Amount,
		Category:    t.Category,
		Description: t.Description,
		Date:        t.Date.Format(dateLayout),
	}
}

// validationErrors — ошибки неверных входных данных.
var validationErrors = []error{
	domain.ErrInvalidAmount,
	domain.ErrInvalidLimit,
	domain.ErrEmptyCategory,
	domain.ErrEmptyDate,
	domain.ErrDateInTheFuture,
	domain.ErrInvalidPeriod,
	domain.ErrInvalidCSV,
}

// toStatus переводит ошибку сервиса в gRPC-статус:
// невалидные данные → InvalidArgument, превышение бюджета → FailedPrecondition,
// таймаут → DeadlineExceeded, отмена → Canceled, остальное → Internal.
func toStatus(op string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request timeout")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, domain.ErrBudgetExceeded.Error())
	}
	for _, v := range validationErrors {
		if errors.Is(err, v) {
			return status.Error(codes.InvalidArgument, err.Error())
		}
	}
	log.Printf("%s: %v", op, err)
	return status.Error(codes.Internal, "internal error")
}
