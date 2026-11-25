# expense-tracker

Домашние задания по дисциплине «Язык Go». По ходу курса здесь собирается
итоговый проект — система аналитики личных трат.

## ДЗ 1 — hello

Программа выводит имя пользователя из переменной окружения `USER`,
аргументы командной строки и версию Go.

```bash
cd hello
go run . first second
```

## ДЗ 2 — Gateway и Ledger

В репозитории два Go-модуля: `gateway` (HTTP-шлюз) и `ledger` (бизнес-логика).

Gateway:

```bash
cd gateway
go run .
# в другом терминале
curl http://localhost:8080/ping   # pong
```

Ledger:

```bash
cd ledger
go run ./cmd/ledger
```

Ledger добавляет несколько транзакций через `AddTransaction` и выводит их
через `ListTransactions`. Транзакция с нулевой суммой отклоняется.

## ДЗ 3 — бюджеты

В Ledger появилась сущность `Budget` (категория, лимит, период) и хранилище
`map[string]Budget`.

- `SetBudget(b Budget)` добавляет или обновляет бюджет категории.
- `AddTransaction` проверяет, что сумма трат по категории вместе с новой
  транзакцией не превышает лимит. Иначе возвращается `budget exceeded`,
  и транзакция не сохраняется.
- `LoadBudgets(r io.Reader)` читает бюджеты из JSON-массива (`ledger/budgets.json`).

```bash
cd ledger
go run ./cmd/ledger
```

Запускать нужно из папки `ledger`, чтобы нашёлся `budgets.json`.

## ДЗ 4 — интерфейс Validatable

```go
type Validatable interface {
	Validate() error
}
```

- `Transaction.Validate()` проверяет, что сумма положительная, категория не
  пустая, а дата задана и не в будущем.
- `Budget.Validate()` проверяет, что категория не пустая и лимит положительный.
- `AddTransaction` и `SetBudget` сначала вызывают `Validate()`. Невалидные
  данные не сохраняются, а ошибка возвращается вызывающему коду.
- `CheckValid(v Validatable)` одинаково работает с `Transaction` и `Budget`;
  это показано в конце `main`.

```bash
cd ledger
go run ./cmd/ledger
```
