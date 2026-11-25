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
