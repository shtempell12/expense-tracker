package api

import (
	"fmt"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

const dateLayout = "2006-01-02"

type CreateTransactionRequest struct {
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"` // YYYY-MM-DD
}

type TransactionResponse struct {
	ID          int     `json:"id"`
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

// ToDomain переводит запрос в доменную транзакцию. Пустая дата — сегодня.
func (r CreateTransactionRequest) ToDomain() (ledger.Transaction, error) {
	date := time.Now()
	if r.Date != "" {
		d, err := time.Parse(dateLayout, r.Date)
		if err != nil {
			return ledger.Transaction{}, fmt.Errorf("date must be in format YYYY-MM-DD, got %q", r.Date)
		}
		date = d
	}
	return ledger.Transaction{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        date,
	}, nil
}

func (r CreateBudgetRequest) ToDomain() ledger.Budget {
	return ledger.Budget{Category: r.Category, Limit: r.Limit}
}

func NewTransactionResponse(t ledger.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          t.ID,
		Amount:      t.Amount,
		Category:    t.Category,
		Description: t.Description,
		Date:        t.Date.Format(dateLayout),
	}
}

func NewBudgetResponse(b ledger.Budget) BudgetResponse {
	return BudgetResponse{Category: b.Category, Limit: b.Limit}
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

func NewReportResponse(r ledger.ReportSummary) ReportResponse {
	resp := ReportResponse{
		From:       r.From,
		To:         r.To,
		Total:      r.Total,
		ByCategory: make(map[string]float64, len(r.Categories)),
		Categories: make([]CategoryReportResponse, 0, len(r.Categories)),
	}
	for _, c := range r.Categories {
		resp.ByCategory[c.Category] = c.Spent
		resp.Categories = append(resp.Categories, CategoryReportResponse(c))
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
