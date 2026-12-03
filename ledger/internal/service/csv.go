package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shtempell12/expense-tracker/ledger/internal/domain"
)

const (
	MaxCSVRows   = 10000
	csvDateLayot = "2006-01-02"
)

// CSVHeader — колонки экспорта. Файл экспорта можно загрузить обратно
// импортом (id при импорте игнорируется).
var CSVHeader = []string{"id", "date", "category", "amount", "description"}

// ExportTransactionsCSV пишет транзакции в CSV по возрастанию даты.
// Возвращает число строк данных.
func (s *ledgerService) ExportTransactionsCSV(ctx context.Context, from, to string, w io.Writer) (int, error) {
	var fromT, toT time.Time
	var err error
	if from != "" {
		if fromT, err = time.Parse(csvDateLayot, from); err != nil {
			return 0, fmt.Errorf("%w: from must be YYYY-MM-DD, got %q", domain.ErrInvalidPeriod, from)
		}
	}
	if to != "" {
		if toT, err = time.Parse(csvDateLayot, to); err != nil {
			return 0, fmt.Errorf("%w: to must be YYYY-MM-DD, got %q", domain.ErrInvalidPeriod, to)
		}
	}
	if !fromT.IsZero() && !toT.IsZero() && toT.Before(fromT) {
		return 0, fmt.Errorf("%w: from must not be after to", domain.ErrInvalidPeriod)
	}

	txs, err := s.expenses.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("list transactions: %w", err)
	}
	sort.SliceStable(txs, func(i, j int) bool {
		if !txs[i].Date.Equal(txs[j].Date) {
			return txs[i].Date.Before(txs[j].Date)
		}
		return txs[i].ID < txs[j].ID
	})

	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range txs {
		d := t.Date.Format(csvDateLayot)
		if (from != "" && d < from) || (to != "" && d > to) {
			continue
		}
		rec := []string{
			strconv.Itoa(t.ID), d, t.Category,
			strconv.FormatFloat(t.Amount, 'f', 2, 64), t.Description,
		}
		if err := cw.Write(rec); err != nil {
			return n, err
		}
		n++
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return n, err
	}
	s.logf("export csv: %d rows (from %q to %q)", n, from, to)
	return n, nil
}

func (s *ledgerService) ImportTransactionsCSV(ctx context.Context, r io.Reader, workers int) (domain.ImportSummary, error) {
	rows, parseErrs, err := ParseTransactionsCSV(r)
	if err != nil {
		return domain.ImportSummary{}, err
	}

	txs := make([]domain.Transaction, len(rows))
	for i, row := range rows {
		txs[i] = row.Tx
	}
	sum, err := s.ImportTransactions(ctx, txs, workers)

	// индексы ошибок импорта → номера строк файла
	errs := make([]domain.ImportError, 0, len(parseErrs)+len(sum.Errors))
	errs = append(errs, parseErrs...)
	for _, e := range sum.Errors {
		errs = append(errs, domain.ImportError{Index: rows[e.Index].Line, Error: e.Error})
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Index < errs[j].Index })

	out := domain.ImportSummary{
		Total:    len(rows) + len(parseErrs),
		Accepted: sum.Accepted,
		Rejected: sum.Rejected + len(parseErrs),
		Errors:   errs,
	}
	return out, err
}

// CSVRow — разобранная строка файла.
type CSVRow struct {
	Line int // номер строки в файле, заголовок — 1
	Tx   domain.Transaction
}

// колонки и их названия в заголовке (регистр не важен)
var csvColumns = map[string][]string{
	"date":        {"date", "дата"},
	"category":    {"category", "категория"},
	"amount":      {"amount", "сумма"},
	"description": {"description", "описание", "комментарий"},
}

// ParseTransactionsCSV разбирает CSV с заголовком. Обязательные колонки:
// date, category, amount; необязательная — description (порядок любой,
// можно по-русски: дата, категория, сумма, описание). Разделитель — запятая,
// точка с запятой или табуляция (определяется по заголовку). Даты —
// YYYY-MM-DD или DD.MM.YYYY, сумма может быть с запятой: 1234,50.
//
// Ошибка всего файла (нет заголовка, нет колонок, слишком много строк) —
// ErrInvalidCSV. Ошибки отдельных строк возвращаются списком, Index = номер строки.
func ParseTransactionsCSV(r io.Reader) ([]CSVRow, []domain.ImportError, error) {
	br := bufio.NewReader(r)
	first, err := br.Peek(4096)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, nil, fmt.Errorf("%w: %v", domain.ErrInvalidCSV, err)
	}
	first = bytes.TrimPrefix(first, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(first)) == 0 {
		return nil, nil, fmt.Errorf("%w: file is empty", domain.ErrInvalidCSV)
	}
	if line, _, ok := bytes.Cut(first, []byte("\n")); ok {
		first = line
	}

	cr := csv.NewReader(br)
	cr.Comma = detectDelimiter(first)
	cr.FieldsPerRecord = -1 // число колонок проверяем сами, чтобы ошибка была на строку
	cr.TrimLeadingSpace = true
	cr.LazyQuotes = true // банковские выгрузки бывают с «кривыми» кавычками

	header, err := cr.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read header: %v", domain.ErrInvalidCSV, err)
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], string(rune(0xFEFF)))
	}
	idx := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(h))
		for col, names := range csvColumns {
			for _, n := range names {
				if h == n {
					idx[col] = i
				}
			}
		}
	}
	var missing []string
	for _, col := range []string{"date", "category", "amount"} {
		if _, ok := idx[col]; !ok {
			missing = append(missing, col)
		}
	}
	if len(missing) > 0 {
		return nil, nil, fmt.Errorf("%w: header must contain columns date, category, amount; missing: %s",
			domain.ErrInvalidCSV, strings.Join(missing, ", "))
	}

	var rows []CSVRow
	var errs []domain.ImportError
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line, _ := cr.FieldPos(0)
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				errs = append(errs, domain.ImportError{Index: pe.StartLine, Error: "bad csv: " + pe.Err.Error()})
				continue
			}
			return nil, nil, fmt.Errorf("%w: %v", domain.ErrInvalidCSV, err)
		}
		if isEmptyRecord(rec) {
			continue
		}
		if len(rows)+len(errs) >= MaxCSVRows {
			return nil, nil, fmt.Errorf("%w: too many rows, max %d", domain.ErrInvalidCSV, MaxCSVRows)
		}
		tx, err := parseCSVRecord(rec, idx)
		if err != nil {
			errs = append(errs, domain.ImportError{Index: line, Error: err.Error()})
			continue
		}
		rows = append(rows, CSVRow{Line: line, Tx: tx})
	}
	if len(rows)+len(errs) == 0 {
		return nil, nil, fmt.Errorf("%w: no data rows", domain.ErrInvalidCSV)
	}
	return rows, errs, nil
}

func parseCSVRecord(rec []string, idx map[string]int) (domain.Transaction, error) {
	get := func(col string) string {
		i, ok := idx[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	for _, col := range []string{"date", "category", "amount"} {
		if idx[col] >= len(rec) {
			return domain.Transaction{}, fmt.Errorf("expected at least %d columns, got %d", idx[col]+1, len(rec))
		}
	}

	date, err := parseCSVDate(get("date"))
	if err != nil {
		return domain.Transaction{}, err
	}
	amountStr := strings.ReplaceAll(strings.ReplaceAll(get("amount"), " ", ""), " ", "")
	amountStr = strings.Replace(amountStr, ",", ".", 1)
	amount, err := strconv.ParseFloat(amountStr, 64)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("amount must be a number, got %q", get("amount"))
	}
	return domain.Transaction{
		Amount:      amount,
		Category:    get("category"),
		Description: get("description"),
		Date:        date,
	}, nil
}

func parseCSVDate(s string) (time.Time, error) {
	for _, layout := range []string{csvDateLayot, "02.01.2006"} {
		if d, err := time.Parse(layout, s); err == nil {
			return d, nil
		}
	}
	return time.Time{}, fmt.Errorf("date must be YYYY-MM-DD or DD.MM.YYYY, got %q", s)
}

func detectDelimiter(header []byte) rune {
	best, bestN := ',', bytes.Count(header, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(header, []byte(string(d))); n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

func isEmptyRecord(rec []string) bool {
	for _, f := range rec {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}
