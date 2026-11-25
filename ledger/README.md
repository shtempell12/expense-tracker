# Ledger

Бизнес-логика системы учёта трат: транзакции, бюджеты по категориям,
проверка лимита и отчёты.

Данные хранятся в PostgreSQL, отчёты (и список бюджетов) кешируются в Redis.

## Структура

| Файл / пакет | Что внутри |
|---|---|
| `ledger.go` | доменные модели и операции: `AddTransaction`, `ListTransactions`, `SetBudget`, `ListBudgets`, `LoadBudgets` |
| `validate.go` | интерфейс `Validatable` и проверки `Transaction` / `Budget` |
| `report.go` | `GetReportSummary` и работа с кешем |
| `store.go` | интерфейс хранилища и реализация в памяти (для тестов) |
| `postgres.go` | реализация хранилища на PostgreSQL |
| `init.go` | `Init` — подключение к PostgreSQL и Redis по env |
| `internal/db` | `sql.Open("pgx", dsn)` + `Ping`, пул соединений, сборка DSN из env |
| `internal/cache` | клиент Redis (`github.com/redis/go-redis/v9`) |
| `migrations/` | миграции Goose |

## База данных и миграции

Поднять PostgreSQL и Redis в Docker:

```bash
docker run -d --name cashcraft-pg -p 5432:5432 \
  -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=cashapp postgres:16
docker run -d --name cashcraft-redis -p 6379:6379 redis:7-alpine
```

Установить Goose и применить миграции:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"

goose -dir ./ledger/migrations postgres "$DATABASE_URL" up      # применить
goose -dir ./ledger/migrations postgres "$DATABASE_URL" down    # откатить последнюю
goose -dir ./ledger/migrations postgres "$DATABASE_URL" status  # посмотреть статус
```

Таблицы:

- `budgets(id, category UNIQUE, limit_amount NUMERIC(14,2) > 0)` — уникальность
  категории позволяет делать upsert бюджета;
- `expenses(id, amount NUMERIC(14,2) <> 0, category, description, date DATE)` +
  индекс по `(category, date)`.

## Переменные окружения

| Переменная | По умолчанию | Описание |
|---|---|---|
| `DATABASE_URL` | — | строка подключения, имеет приоритет |
| `DB_HOST`, `DB_PORT` | `localhost`, `5432` | если `DATABASE_URL` не задана |
| `DB_USER`, `DB_PASS` | `postgres`, `postgres` | |
| `DB_NAME` | `cashapp` | |
| `REDIS_ADDR` | `localhost:6379` | |
| `REDIS_DB` | `0` | |
| `REDIS_PASSWORD` | пусто | |

Если PostgreSQL недоступен, Ledger пишет понятную ошибку и завершается.
Если недоступен Redis — работает дальше без кеша (пишет предупреждение в лог).

## Запуск

```bash
cd ledger
DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" \
REDIS_ADDR=localhost:6379 \
go run ./cmd/ledger
```

`cmd/ledger` подключается к базе и Redis, загружает бюджеты из `budgets.json`
(upsert), выводит бюджеты и транзакции из базы и дважды строит отчёт за текущий
месяц — второй раз он берётся из кеша:

```
ledger: connected to PostgreSQL
ledger: connected to Redis localhost:6379 (db 0)
report 2026-11-01..2026-11-25: cache miss
report 2026-11-01..2026-11-25: cache hit
```

## Кеш

| Ключ | TTL | Когда сбрасывается |
|---|---|---|
| `report:summary:<from>:<to>` | 30 с | после `AddTransaction` и `SetBudget` |
| `budgets:all` | 30 с | после `SetBudget` |

## Тесты

```bash
go test ./... -race
# + интеграционный тест на настоящем PostgreSQL (база очищается!)
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable" go test ./... -race
```
