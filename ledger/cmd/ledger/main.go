package main

import (
	"fmt"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

func main() {
	fmt.Println("Ledger service started")

	txs := []ledger.Transaction{
		{Amount: 1200, Category: "еда", Description: "продукты", Date: time.Now()},
		{Amount: 350, Category: "транспорт", Description: "метро", Date: time.Now()},
		{Amount: 2500, Category: "развлечения", Description: "кино", Date: time.Now()},
		{Amount: 0, Category: "еда", Description: "пустая транзакция", Date: time.Now()},
	}

	for _, tx := range txs {
		if err := ledger.AddTransaction(tx); err != nil {
			fmt.Printf("не удалось добавить %q: %v\n", tx.Description, err)
		}
	}

	fmt.Println("Транзакции:")
	for _, tx := range ledger.ListTransactions() {
		fmt.Printf("  #%d %-12s %8.2f  %s (%s)\n",
			tx.ID, tx.Category, tx.Amount, tx.Description, tx.Date.Format("2006-01-02"))
	}
}
