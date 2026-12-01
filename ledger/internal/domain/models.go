// Package domain — сущности Ledger и контракты доступа к данным.
// Не зависит ни от базы, ни от HTTP.
package domain

import "time"

type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        time.Time
}

type Budget struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}

type CategoryReport struct {
	Category string
	Spent    float64
	Limit    float64 // 0 — бюджета нет
	Percent  float64 // процент использования бюджета
}

type ReportSummary struct {
	From       string
	To         string
	Total      float64
	Categories []CategoryReport

	// FromCache — отчёт взят из кеша. В сам кеш не сохраняется.
	FromCache bool `json:"-"`
}

// ImportError — ошибка импорта одного элемента пакета.
type ImportError struct {
	Index int    // индекс элемента во входном массиве
	Error string // причина отказа
}

// ImportSummary — итог пакетного импорта транзакций.
type ImportSummary struct {
	Total    int
	Accepted int
	Rejected int
	Errors   []ImportError // отсортированы по Index
}
