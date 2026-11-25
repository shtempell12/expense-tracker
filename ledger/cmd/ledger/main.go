package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

func main() {
	fmt.Println("Ledger service started")

	if err := loadBudgetsFromFile("budgets.json"); err != nil {
		log.Fatalf("load budgets: %v", err)
	}
	fmt.Println("Бюджеты загружены из budgets.json")

	// обновляем лимит через SetBudget
	if err := ledger.SetBudget(ledger.Budget{Category: "транспорт", Limit: 1000}); err != nil {
		log.Fatalf("set budget: %v", err)
	}
	b, _ := ledger.GetBudget("транспорт")
	fmt.Printf("Новый лимит на транспорт: %.2f\n", b.Limit)

	// невалидный бюджет не сохраняется
	if err := ledger.SetBudget(ledger.Budget{Category: "такси", Limit: -100}); err != nil {
		log.Printf("бюджет не установлен: %v", err)
	}

	fmt.Println("\n--- Добавление транзакций ---")
	txs := []ledger.Transaction{
		{Amount: 1200, Category: "еда", Description: "продукты"},
		{Amount: 3500, Category: "еда", Description: "ресторан"},
		{Amount: 800, Category: "еда", Description: "доставка (превысит лимит 5000)"},
		{Amount: 350, Category: "транспорт", Description: "метро"},
		{Amount: 900, Category: "транспорт", Description: "такси (превысит лимит 1000)"},
		{Amount: 4000, Category: "одежда", Description: "куртка (бюджета нет)"},
		{Amount: 0, Category: "еда", Description: "нулевая сумма"},
		{Amount: -50, Category: "еда", Description: "отрицательная сумма"},
		{Amount: 100, Category: "", Description: "без категории"},
	}

	for _, tx := range txs {
		tx.Date = time.Now()
		_, err := ledger.AddTransaction(tx)
		switch {
		case err == nil:
			fmt.Printf("OK      %s: %.2f — %s\n", tx.Category, tx.Amount, tx.Description)
		case errors.Is(err, ledger.ErrBudgetExceeded):
			fmt.Printf("ОТКАЗ   %v\n", err)
		default:
			fmt.Printf("ОШИБКА  %q: %v\n", tx.Description, err)
		}
	}

	fmt.Println("\nСохранённые транзакции:")
	for _, tx := range ledger.ListTransactions() {
		fmt.Printf("  #%d %s %.2f — %s (%s)\n",
			tx.ID, tx.Category, tx.Amount, tx.Description, tx.Date.Format("2006-01-02"))
	}

	fmt.Println("\n--- Проверка через интерфейс Validatable ---")
	items := []ledger.Validatable{
		ledger.Transaction{Amount: 500, Category: "еда", Date: time.Now()},
		ledger.Transaction{Amount: 0, Category: "еда", Date: time.Now()},
		ledger.Transaction{Amount: 100, Category: "еда"},
		ledger.Budget{Category: "кафе", Limit: 3000},
		ledger.Budget{Category: "", Limit: 3000},
		ledger.Budget{Category: "кафе", Limit: 0},
	}
	for _, v := range items {
		if err := ledger.CheckValid(v); err != nil {
			fmt.Printf("%-20T invalid: %v\n", v, err)
		} else {
			fmt.Printf("%-20T valid\n", v)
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
