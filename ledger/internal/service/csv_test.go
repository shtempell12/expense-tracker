package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

func TestParseTransactionsCSV(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		in        string
		wantRows  int
		wantLines []int // строки с ошибками
		wantErr   bool  // ошибка всего файла
	}{
		{"comma", "date,category,amount,description\n2025-09-10,еда,450.50,ланч\n2025-09-11,кафе,200,\n", 2, nil, false},
		{"semicolon, russian header, comma decimals", "Дата;Категория;Сумма;Описание\n10.09.2025;еда;1 234,50;обед\n", 1, nil, false},
		{"tab, other column order, no description", "amount\tdate\tcategory\n10\t2025-09-10\tеда\n", 1, nil, false},
		{"export format with id", "id,date,category,amount,description\n7,2025-09-10,еда,1.00,x\n", 1, nil, false},
		{"bom and empty lines", "\xef\xbb\xbfdate,category,amount\n\n2025-09-10,еда,1\n,,\n", 1, nil, false},
		{"bad rows", "date,category,amount\n2025-09-10,еда,abc\n2025/09/10,еда,1\n2025-09-10,еда\n2025-09-10,еда,5\n", 1, []int{2, 3, 4}, false},
		{"empty file", "", 0, nil, true},
		{"header only", "date,category,amount\n", 0, nil, true},
		{"missing columns", "date,sum\n2025-09-10,1\n", 0, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rows, errs, err := ParseTransactionsCSV(strings.NewReader(tt.in))
			if tt.wantErr {
				if !errors.Is(err, domain.ErrInvalidCSV) {
					t.Fatalf("err = %v, want ErrInvalidCSV", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != tt.wantRows {
				t.Errorf("rows = %d, want %d (%+v)", len(rows), tt.wantRows, rows)
			}
			if len(errs) != len(tt.wantLines) {
				t.Fatalf("errors = %+v, want lines %v", errs, tt.wantLines)
			}
			for i, l := range tt.wantLines {
				if errs[i].Index != l {
					t.Errorf("errors[%d].line = %d, want %d", i, errs[i].Index, l)
				}
			}
		})
	}

	t.Run("values", func(t *testing.T) {
		t.Parallel()
		rows, _, err := ParseTransactionsCSV(strings.NewReader("Дата;Категория;Сумма;Описание\n10.09.2025;еда;1 234,50;обед\n"))
		if err != nil {
			t.Fatal(err)
		}
		got := rows[0]
		want := domain.Transaction{Amount: 1234.5, Category: "еда", Description: "обед", Date: time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)}
		if got.Line != 2 || got.Tx != want {
			t.Errorf("row = %+v, want line 2 %+v", got, want)
		}
	})

	t.Run("too many rows", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString("date,category,amount\n")
		for i := 0; i <= MaxCSVRows; i++ {
			b.WriteString("2025-09-10,еда,1\n")
		}
		if _, _, err := ParseTransactionsCSV(strings.NewReader(b.String())); !errors.Is(err, domain.ErrInvalidCSV) {
			t.Errorf("err = %v, want ErrInvalidCSV", err)
		}
	})
}

func TestImportTransactionsCSV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := newTestService(nil)
	if _, err := svc.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 500}); err != nil {
		t.Fatal(err)
	}
	in := "date,category,amount,description\n" +
		"2025-09-10,еда,300,обед\n" + // 2 ok
		"2025-09-10,еда,-5,\n" + // 3 сумма
		"плохая,кафе,10,\n" + // 4 дата
		"2025-09-11,транспорт,100,метро\n" + // 5 ok
		"2025-09-12,еда,300,ужин\n" // 6 бюджет
	sum, err := svc.ImportTransactionsCSV(ctx, strings.NewReader(in), 1)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 5 || sum.Accepted != 2 || sum.Rejected != 3 {
		t.Fatalf("summary = %+v", sum)
	}
	wantLines := []int{3, 4, 6}
	wantErr := []string{"amount must be positive", "date must be", "budget exceeded"}
	for i, e := range sum.Errors {
		if e.Index != wantLines[i] || !strings.Contains(e.Error, wantErr[i]) {
			t.Errorf("errors[%d] = %+v, want line %d %q", i, e, wantLines[i], wantErr[i])
		}
	}

	if _, err := svc.ImportTransactionsCSV(ctx, strings.NewReader("foo,bar\n1,2\n"), 1); !errors.Is(err, domain.ErrInvalidCSV) {
		t.Errorf("bad header: err = %v", err)
	}
}

func TestExportTransactionsCSV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := newTestService(nil)
	for _, tx := range []domain.Transaction{
		{Amount: 10, Category: "еда", Description: "с запятой, и \"кавычками\"", Date: time.Date(2025, 9, 12, 0, 0, 0, 0, time.UTC)},
		{Amount: 20.5, Category: "кафе", Date: time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)},
		{Amount: 30, Category: "еда", Date: time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC)},
	} {
		if _, err := svc.AddTransaction(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	n, err := svc.ExportTransactionsCSV(ctx, "2025-09-01", "2025-09-30", &buf)
	if err != nil {
		t.Fatal(err)
	}
	want := "id,date,category,amount,description\n" +
		"2,2025-09-10,кафе,20.50,\n" +
		"1,2025-09-12,еда,10.00,\"с запятой, и \"\"кавычками\"\"\"\n"
	if n != 2 || buf.String() != want {
		t.Errorf("n = %d, csv =\n%s\nwant\n%s", n, buf.String(), want)
	}

	// экспорт без периода → все 3, и его можно загрузить обратно
	buf.Reset()
	if n, _ := svc.ExportTransactionsCSV(ctx, "", "", &buf); n != 3 {
		t.Errorf("all: n = %d, want 3", n)
	}
	rows, errs, err := ParseTransactionsCSV(&buf)
	if err != nil || len(rows) != 3 || len(errs) != 0 {
		t.Errorf("re-import: rows %d, errs %v, err %v", len(rows), errs, err)
	}

	for _, p := range [][2]string{{"2025-13-01", ""}, {"", "x"}, {"2025-10-01", "2025-09-01"}} {
		if _, err := svc.ExportTransactionsCSV(ctx, p[0], p[1], &buf); !errors.Is(err, domain.ErrInvalidPeriod) {
			t.Errorf("period %v: err = %v", p, err)
		}
	}
}
