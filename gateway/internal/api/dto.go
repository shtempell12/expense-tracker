package api

import (
	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const dateLayout = "2006-01-02"

type CreateTransactionRequest struct {
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"` // YYYY-MM-DD, пусто — сегодня
}

type TransactionResponse struct {
	ID          int64   `json:"id"`
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

type CreateBudgetRequest struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}

type BudgetResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type ReadyResponse struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ToProto — запрос для Ledger. Проверка полей и разбор даты — на стороне
// Ledger, ошибки приходят как InvalidArgument.
func (r CreateTransactionRequest) ToProto() *ledgerv1.CreateTransactionRequest {
	return &ledgerv1.CreateTransactionRequest{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        r.Date,
	}
}

func (r CreateBudgetRequest) ToProto() *ledgerv1.CreateBudgetRequest {
	return &ledgerv1.CreateBudgetRequest{Category: r.Category, Limit: r.Limit}
}

func NewTransactionResponse(t *ledgerv1.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          t.GetId(),
		Amount:      t.GetAmount(),
		Category:    t.GetCategory(),
		Description: t.GetDescription(),
		Date:        t.GetDate(),
	}
}

func NewBudgetResponse(b *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{Category: b.GetCategory(), Limit: b.GetLimit()}
}

type CategoryReportResponse struct {
	Category string  `json:"category"`
	Spent    float64 `json:"spent"`
	Limit    float64 `json:"limit"`
	Percent  float64 `json:"percent"`
}

type ReportResponse struct {
	From  string  `json:"from"`
	To    string  `json:"to"`
	Total float64 `json:"total"`
	// ByCategory — суммы по категориям: {"еда": 1234.56, "транспорт": 789}
	ByCategory map[string]float64 `json:"by_category"`
	// Categories — подробно: сумма, лимит бюджета и процент его выполнения
	Categories []CategoryReportResponse `json:"categories"`
}

func NewReportResponse(r *ledgerv1.ReportSummaryResponse) ReportResponse {
	resp := ReportResponse{
		From:       r.GetFrom(),
		To:         r.GetTo(),
		Total:      r.GetTotal(),
		ByCategory: make(map[string]float64, len(r.GetTotals())),
		Categories: make([]CategoryReportResponse, 0, len(r.GetCategories())),
	}
	for k, v := range r.GetTotals() {
		resp.ByCategory[k] = v
	}
	for _, c := range r.GetCategories() {
		resp.Categories = append(resp.Categories, CategoryReportResponse{
			Category: c.GetCategory(), Spent: c.GetSpent(), Limit: c.GetLimit(), Percent: c.GetPercent(),
		})
	}
	return resp
}

type BulkErrorResponse struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type BulkImportResponse struct {
	Total    int                 `json:"total"`
	Accepted int                 `json:"accepted"`
	Rejected int                 `json:"rejected"`
	Errors   []BulkErrorResponse `json:"errors"`
}

// BulkTimeoutResponse — ответ 504 при прерванном импорте: ошибка и то,
// что успели обработать.
type BulkTimeoutResponse struct {
	Error   string             `json:"error"`
	Partial BulkImportResponse `json:"partial"`
}

func NewBulkImportResponse(r *ledgerv1.ImportTransactionsResponse) BulkImportResponse {
	resp := BulkImportResponse{
		Total:    int(r.GetTotal()),
		Accepted: int(r.GetAccepted()),
		Rejected: int(r.GetRejected()),
		Errors:   make([]BulkErrorResponse, 0, len(r.GetErrors())),
	}
	for _, e := range r.GetErrors() {
		resp.Errors = append(resp.Errors, BulkErrorResponse{Index: int(e.GetIndex()), Error: e.GetError()})
	}
	return resp
}
