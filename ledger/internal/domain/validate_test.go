package domain

import (
	"errors"
	"testing"
	"time"
)

var testDate = time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)

func TestTransactionValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tx      Transaction
		wantErr error
	}{
		{"valid", Transaction{Amount: 450, Category: "еда", Date: testDate}, nil},
		{"valid without description", Transaction{Amount: 0.01, Category: "еда", Date: testDate}, nil},
		{"zero amount", Transaction{Amount: 0, Category: "еда", Date: testDate}, ErrInvalidAmount},
		{"negative amount", Transaction{Amount: -100, Category: "еда", Date: testDate}, ErrInvalidAmount},
		{"empty category", Transaction{Amount: 100, Category: "", Date: testDate}, ErrEmptyCategory},
		{"spaces in category", Transaction{Amount: 100, Category: "   ", Date: testDate}, ErrEmptyCategory},
		{"zero date", Transaction{Amount: 100, Category: "еда"}, ErrEmptyDate},
		{"future date", Transaction{Amount: 100, Category: "еда", Date: time.Now().AddDate(0, 0, 7)}, ErrDateInTheFuture},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErrorIs(t, tt.tx.Validate(), tt.wantErr)
		})
	}
}

func TestBudgetValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		b       Budget
		wantErr error
	}{
		{"valid", Budget{Category: "еда", Limit: 5000}, nil},
		{"zero limit", Budget{Category: "еда", Limit: 0}, ErrInvalidLimit},
		{"negative limit", Budget{Category: "еда", Limit: -1}, ErrInvalidLimit},
		{"empty category", Budget{Category: "", Limit: 5000}, ErrEmptyCategory},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErrorIs(t, tt.b.Validate(), tt.wantErr)
		})
	}
}

func TestCheckValid(t *testing.T) {
	t.Parallel()

	items := []struct {
		name    string
		v       Validatable
		wantErr bool
	}{
		{"transaction ok", Transaction{Amount: 1, Category: "еда", Date: testDate}, false},
		{"transaction bad", Transaction{}, true},
		{"budget ok", Budget{Category: "еда", Limit: 1}, false},
		{"budget bad", Budget{}, true},
	}
	for _, it := range items {
		t.Run(it.name, func(t *testing.T) {
			t.Parallel()
			if err := CheckValid(it.v); (err != nil) != it.wantErr {
				t.Fatalf("CheckValid() error = %v, wantErr %v", err, it.wantErr)
			}
		})
	}
}

func assertErrorIs(t *testing.T, got, want error) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("expected no error, got %v", got)
		}
		return
	}
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}
