# Ledger

Бизнес-логика системы учёта трат: транзакции, бюджеты по категориям,
проверка лимита и отчёты.

Данные хранятся в PostgreSQL, отчёты (и список бюджетов) кешируются в Redis.

## Структура (чистая архитектура)

```
ledger/
├── ledger.go                  публичный фасад: интерфейс Service, доменные типы, фабрика New
├── cmd/ledger/main.go         демо-запуск: бюджеты из budgets.json + отчёт
├── migrations/                миграции Goose
└── internal/
    ├── domain/                сущности, валидация, ошибки, интерфейсы репозиториев
    ├── repository/
    │   ├── pg/                реализация репозиториев на PostgreSQL (весь SQL здесь)
    │   └── memory/            реализация в памяти (для тестов)
    ├── service/               бизнес-логика: валидация, правило бюджета, отчёт, кеш
    ├── app/                   сборка: конфиг из env → подключения → репозитории → сервис
    ├── db/                    sql.Open("pgx") + Ping, пул соединений, DSN из env
    └── cache/                 клиент Redis
```

Зависимости направлены внутрь:

```
gateway ──► ledger (фасад) ──► internal/app ──► repository/pg ──► domain
                                    │          repository/memory ─► domain
                                    └────────► service ──────────► domain
```

- `domain` ни от чего не зависит (нет SQL и HTTP);
- `repository/pg` зависит от `domain` и `database/sql`, но не от сервиса и Gateway;
- `service` работает только с интерфейсами `domain.BudgetRepository` и
  `domain.ExpenseRepository` и не знает, где лежат данные;
- `app` — единственное место, которое знает про конкретные реализации и
  собирает из них сервис;
- Gateway видит только интерфейс `ledger.Service` и фабрику `ledger.New`.

Пакеты из `internal/` по правилам Go нельзя импортировать из другого модуля
(Gateway — отдельный модуль), поэтому наружу выставлен тонкий фасад
`ledger.go`: в нём только алиасы типов и фабрика, логики там нет.

### Контракты репозиториев

```go
type BudgetRepository interface {
	Upsert(ctx, Budget) error
	GetByCategory(ctx, category) (Budget, bool, error)
	List(ctx) ([]Budget, error)
}

type ExpenseRepository interface {
	Add(ctx, Transaction) (int, error)
	List(ctx) ([]Transaction, error)
	SumByCategory(ctx, category) (float64, error)
	SumByCategoryInPeriod(ctx, from, to) (map[string]float64, error)
}
```

### Сервис и фабрика

```go
type Service interface {
	SetBudget(ctx, Budget) (Budget, error)
	ListBudgets(ctx) ([]Budget, error)
	AddTransaction(ctx, Transaction) (Transaction, error)
	ListTransactions(ctx) ([]Transaction, error)
	GetReportSummary(ctx, from, to string) (ReportSummary, error)
}

// читает env, подключается к PostgreSQL (Ping с ctx) и Redis,
// собирает репозитории и сервис. Миграции не запускает.
svc, closeFn, err := ledger.New(ctx)
```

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

- `internal/domain` — table-driven тесты валидации;
- `internal/service` — правило бюджета, upsert, отчёт, кеш (на репозиториях
  в памяти и фейковом кеше, каждый тест со своим экземпляром сервиса);
- `internal/repository/pg` — интеграционные тесты SQL на настоящем PostgreSQL.

```bash
go test ./... -race
# + интеграционные тесты PostgreSQL (таблицы очищаются!)
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable" go test ./... -race
```
