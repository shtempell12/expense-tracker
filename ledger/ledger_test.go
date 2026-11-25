package ledger

import (
	"errors"
	"strings"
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
			err := tt.tx.Validate()
			assertErrorIs(t, err, tt.wantErr)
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

// Тесты ниже меняют общее состояние пакета, поэтому без t.Parallel.

func TestAddTransactionBudget(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	if err := SetBudget(Budget{Category: "еда", Limit: 5000}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}

	t.Run("within limit", func(t *testing.T) {
		tx, err := AddTransaction(Transaction{Amount: 4000, Category: "еда", Date: testDate})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tx.ID != 1 {
			t.Errorf("ID = %d, want 1", tx.ID)
		}
	})

	t.Run("exactly limit", func(t *testing.T) {
		if _, err := AddTransaction(Transaction{Amount: 1000, Category: "еда", Date: testDate}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("exceeded", func(t *testing.T) {
		before := countTransactions(t)
		_, err := AddTransaction(Transaction{Amount: 0.01, Category: "еда", Date: testDate})
		assertErrorIs(t, err, ErrBudgetExceeded)
		if after := countTransactions(t); after != before {
			t.Errorf("transactions count changed: %d -> %d", before, after)
		}
	})

	t.Run("no budget for category", func(t *testing.T) {
		if _, err := AddTransaction(Transaction{Amount: 100000, Category: "одежда", Date: testDate}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid transaction is not saved", func(t *testing.T) {
		before := countTransactions(t)
		_, err := AddTransaction(Transaction{Amount: -5, Category: "еда", Date: testDate})
		assertErrorIs(t, err, ErrInvalidAmount)
		if after := countTransactions(t); after != before {
			t.Errorf("transactions count changed: %d -> %d", before, after)
		}
	})
}

func TestSetBudgetUpdatesLimit(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	mustSetBudget(t, Budget{Category: "еда", Limit: 1000})
	mustSetBudget(t, Budget{Category: "еда", Limit: 3000})
	mustSetBudget(t, Budget{Category: "кафе", Limit: 500})

	list := mustListBudgets(t)
	if len(list) != 2 {
		t.Fatalf("len(mustListBudgets(t)) = %d, want 2", len(list))
	}
	if list[0].Category != "еда" || list[0].Limit != 3000 {
		t.Errorf("first budget = %+v, want еда/3000", list[0])
	}

	if err := SetBudget(Budget{Category: "еда", Limit: 0}); !errors.Is(err, ErrInvalidLimit) {
		t.Errorf("SetBudget(limit 0) error = %v, want %v", err, ErrInvalidLimit)
	}
	if b, _, _ := GetBudget("еда"); b.Limit != 3000 {
		t.Errorf("invalid budget overwrote limit: %v", b.Limit)
	}
}

func TestListTransactionsReturnsCopy(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	if _, err := AddTransaction(Transaction{Amount: 10, Category: "еда", Date: testDate}); err != nil {
		t.Fatal(err)
	}
	list := mustListTransactions(t)
	list[0].Amount = 999

	if got := mustListTransactions(t)[0].Amount; got != 10 {
		t.Errorf("storage was modified through returned slice: amount = %v", got)
	}
}

func TestLoadBudgets(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantErr   string
		wantCount int
	}{
		{"ok", `[{"category":"еда","limit":5000},{"category":"кафе","limit":2000}]`, "", 2},
		{"empty array", `[]`, "", 0},
		{"broken json", `[{"category":`, "parse budgets json", 0},
		{"not an array", `{"category":"еда","limit":1}`, "parse budgets json", 0},
		{"invalid budget", `[{"category":"еда","limit":-1}]`, "budget #1", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Reset()
			t.Cleanup(Reset)

			err := LoadBudgets(strings.NewReader(tt.input))
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
			if got := len(mustListBudgets(t)); got != tt.wantCount {
				t.Errorf("budgets count = %d, want %d", got, tt.wantCount)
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

func mustSetBudget(t *testing.T, b Budget) {
	t.Helper()
	if err := SetBudget(b); err != nil {
		t.Fatalf("SetBudget(%+v): %v", b, err)
	}
}

func mustListTransactions(t *testing.T) []Transaction {
	t.Helper()
	list, err := ListTransactions()
	if err != nil {
		t.Fatalf("ListTransactions: %v", err)
	}
	return list
}

func countTransactions(t *testing.T) int {
	t.Helper()
	return len(mustListTransactions(t))
}

func mustListBudgets(t *testing.T) []Budget {
	t.Helper()
	list, err := ListBudgets()
	if err != nil {
		t.Fatalf("ListBudgets: %v", err)
	}
	return list
}
