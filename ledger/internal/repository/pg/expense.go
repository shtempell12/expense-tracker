package pg

import (
	"context"
	"database/sql"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

const dateLayout = "2006-01-02"

type ExpenseRepo struct {
	db *sql.DB
}

var _ domain.ExpenseRepository = (*ExpenseRepo)(nil)

func NewExpenseRepo(db *sql.DB) *ExpenseRepo {
	return &ExpenseRepo{db: db}
}

func (r *ExpenseRepo) Add(ctx context.Context, tx domain.Transaction) (int, error) {
	var id int
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO expenses (amount, category, description, date)
		VALUES ($1, $2, $3, $4) RETURNING id`,
		tx.Amount, tx.Category, tx.Description, tx.Date.Format(dateLayout)).Scan(&id)
	return id, err
}

func (r *ExpenseRepo) List(ctx context.Context) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, amount, category, COALESCE(description, ''), date
		FROM expenses ORDER BY date DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.Transaction{}
	for rows.Next() {
		var t domain.Transaction
		if err := rows.Scan(&t.ID, &t.Amount, &t.Category, &t.Description, &t.Date); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *ExpenseRepo) SumByCategory(ctx context.Context, category string) (float64, error) {
	var sum float64
	err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE category = $1`, category).Scan(&sum)
	return sum, err
}

func (r *ExpenseRepo) SumByCategoryInPeriod(ctx context.Context, from, to time.Time) (map[string]float64, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT category, SUM(amount) FROM expenses
		WHERE date BETWEEN $1 AND $2
		GROUP BY category`,
		from.Format(dateLayout), to.Format(dateLayout))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]float64{}
	for rows.Next() {
		var (
			cat string
			sum float64
		)
		if err := rows.Scan(&cat, &sum); err != nil {
			return nil, err
		}
		out[cat] = sum
	}
	return out, rows.Err()
}
