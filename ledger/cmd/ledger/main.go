package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

func main() {
	ctx := context.Background()

	if err := ledger.Init(ctx); err != nil {
		log.Fatalf("ledger: %v\nПроверьте, что PostgreSQL запущен и задан DATABASE_URL (или DB_HOST, DB_PORT, ...)", err)
	}
	defer ledger.Close()

	fmt.Println("Ledger service started")

	if err := loadBudgetsFromFile("budgets.json"); err != nil {
		log.Fatalf("load budgets: %v", err)
	}

	budgets, err := ledger.ListBudgets()
	if err != nil {
		log.Fatalf("list budgets: %v", err)
	}
	fmt.Println("\nБюджеты в базе:")
	for _, b := range budgets {
		fmt.Printf("  %-12s %10.2f\n", b.Category, b.Limit)
	}

	txs, err := ledger.ListTransactions()
	if err != nil {
		log.Fatalf("list transactions: %v", err)
	}
	fmt.Printf("\nТранзакций в базе: %d\n", len(txs))
	for _, tx := range txs {
		fmt.Printf("  #%d %s %s %.2f — %s\n",
			tx.ID, tx.Date.Format("2006-01-02"), tx.Category, tx.Amount, tx.Description)
	}

	// отчёт за текущий месяц, два раза подряд — второй раз из кеша
	n := time.Now()
	from := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	to := n.Format("2006-01-02")
	for i := 1; i <= 2; i++ {
		start := time.Now()
		rep, err := ledger.GetReportSummary(ctx, from, to)
		if err != nil {
			log.Fatalf("report: %v", err)
		}
		fmt.Printf("\nОтчёт %s..%s (вызов %d, из кеша: %v, %s): итого %.2f\n",
			from, to, i, rep.FromCache, time.Since(start).Round(time.Microsecond), rep.Total)
		for _, c := range rep.Categories {
			fmt.Printf("  %-12s %10.2f  лимит %10.2f  %6.2f%%\n", c.Category, c.Spent, c.Limit, c.Percent)
		}
	}
}

func loadBudgetsFromFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	return ledger.LoadBudgets(bufio.NewReader(f))
}
