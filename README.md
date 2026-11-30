# expense-tracker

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

## ДЗ 5 — REST API в Gateway

Gateway импортирует пакет `ledger` из этого же репозитория (`require` + `replace`
в `gateway/go.mod`) и вызывает его функции. Хранилище пока в памяти.

HTTP-слой лежит в `gateway/internal/api`:

- `dto.go` — DTO запросов и ответов и функции преобразования DTO ↔ доменные модели;
- `handlers.go` — обработчики;
- `middleware.go` — логирование (метод, путь, статус, длительность) и единый `Content-Type`;
- `router.go` — маршруты под префиксом `/api`.

### Эндпоинты

| Метод | Путь | Описание | Коды |
|---|---|---|---|
| GET | `/ping` | проверка, что сервис жив | 200 |
| POST | `/api/transactions` | создать транзакцию | 201, 400, 409, 500 |
| GET | `/api/transactions` | список транзакций | 200 |
| POST | `/api/budgets` | создать или обновить бюджет категории | 201, 400, 500 |
| GET | `/api/budgets` | список бюджетов | 200 |

Все ответы приходят с `Content-Type: application/json; charset=utf-8`.
Ошибки возвращаются в одном формате: `{"error": "описание"}`.

- 400 — невалидный JSON или данные не прошли `Validate()`;
- 409 — превышен бюджет категории (`{"error":"budget exceeded"}`);
- 500 — прочие внутренние ошибки.

Дата передаётся строкой `YYYY-MM-DD`. Если её не указать, берётся сегодняшняя.

### Примеры cURL

```bash
cd gateway && go run .

curl http://localhost:8080/ping

curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":5000}'

curl http://localhost:8080/api/budgets

curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'

curl http://localhost:8080/api/transactions

# превышение бюджета — 409
curl -i -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":10000,"category":"еда","description":"банкет","date":"2025-09-11"}'

# ошибка валидации — 400
curl -i -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":0,"category":"еда","date":"2025-09-11"}'
```

## ДЗ 6 — тестирование

- `ledger/ledger_test.go` — table-driven unit-тесты домена: `Transaction.Validate`,
  `Budget.Validate`, `CheckValid`, правило бюджета в `AddTransaction`
  (после отказа транзакция не появляется в `ListTransactions`),
  upsert в `SetBudget`, `LoadBudgets`.
- `gateway/internal/api/handlers_test.go` — HTTP-тесты через `httptest`:
  POST/GET `/api/budgets` и `/api/transactions`, коды 201/200/400/409/404/405,
  формат `{"error": "..."}` и `Content-Type: application/json; charset=utf-8`.

Тесты, которые не трогают общее состояние, помечены `t.Parallel()`. Остальные
изолированы через `ledger.Reset()` в начале теста и в `t.Cleanup`.

В корне лежит `go.work`, поэтому тесты всех модулей запускаются одной командой:

```bash
go test ./gateway/... ./ledger/... ./hello/... -race -cover -coverprofile=cover.out
go tool cover -func=cover.out | tail -1
go tool cover -html=cover.out -o cover.html
```

Покрытие тестами: пакет `ledger` — 100%, `gateway/internal/api` — ~94%,
всего по проекту (вместе с `main`) — ~67%.

## ДЗ 7 — PostgreSQL и Redis

Ledger теперь хранит транзакции и бюджеты в **PostgreSQL** (таблицы `budgets` и
`expenses`, миграции Goose в `ledger/migrations`), а отчёты кеширует в
**Redis** на 30 секунд. Gateway обращается к тем же HTTP-эндпоинтам, контракты
не поменялись — кеш для него прозрачен. Подробности — в
[ledger/README.md](ledger/README.md) и [gateway/README.md](gateway/README.md).

Все настройки берутся из переменных окружения, пример — в `.env.example`.

### Порядок запуска

```bash
# 1. PostgreSQL и Redis
docker run -d --name cashcraft-pg -p 5432:5432 \
  -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=cashapp postgres:16
docker run -d --name cashcraft-redis -p 6379:6379 redis:7-alpine

# 2. миграции
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
export REDIS_ADDR=localhost:6379
goose -dir ./ledger/migrations postgres "$DATABASE_URL" up

# 3. Ledger (загрузит бюджеты из budgets.json и покажет отчёт)
(cd ledger && go run ./cmd/ledger)

# 4. Gateway
(cd gateway && go run .)
```

### Проверка

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" -d '{"category":"еда","limit":5000}'

curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2026-11-10"}'

# превышение лимита — 409, запись в expenses не появляется
curl -i -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":9000,"category":"еда","description":"банкет","date":"2026-11-13"}'

curl http://localhost:8080/api/transactions
curl http://localhost:8080/api/budgets

# отчёт два раза подряд: X-Cache: MISS, потом X-Cache: HIT
curl -i "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
curl -i "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
```

Ответ отчёта:

```json
{
  "from": "2026-11-01", "to": "2026-11-30", "total": 1650,
  "categories": [
    {"category": "транспорт", "spent": 1200, "limit": 2000, "percent": 60},
    {"category": "еда", "spent": 450, "limit": 6000, "percent": 7.5}
  ]
}
```

В логе Gateway видно попадание в кеш:

```
report 2026-11-01..2026-11-30: cache miss
GET /api/reports/summary 200 2.94ms
report 2026-11-01..2026-11-30: cache hit
GET /api/reports/summary 200 546µs
```

После перезапуска Gateway/Ledger `GET /api/transactions` возвращает те же
данные — они лежат в базе.

Посмотреть данные прямо в базе:

```bash
docker exec cashcraft-pg psql -U postgres -d cashapp -c "select * from budgets" -c "select * from expenses"
```

### Тесты и покрытие

Unit- и HTTP-тесты работают без базы (Ledger в тестах переключается на хранилище
в памяти через `ledger.Reset()`, кеш подменяется фейком). Интеграционный тест
PostgreSQL запускается, если задан `TEST_DATABASE_URL`:

```bash
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable" \
  go test ./gateway/... ./ledger/... ./hello/... -race -cover -coverprofile=cover.out
go tool cover -func=cover.out | tail -1
```

Покрытие: `gateway/internal/api` — ~88%, `ledger` — ~82% (с PostgreSQL),
всего — ~64%.

## ДЗ 8 — чистая архитектура

Ledger разбит на слои `domain → repository → service`, плюс слой сборки `app`:

| Слой | Пакет | Что делает |
|---|---|---|
| домен | `ledger/internal/domain` | сущности `Transaction`, `Budget`, их `Validate()`, ошибки, интерфейсы репозиториев |
| репозитории | `ledger/internal/repository/pg` | SQL для PostgreSQL, реализуют доменные интерфейсы |
| | `ledger/internal/repository/memory` | то же в памяти, для тестов |
| сервис | `ledger/internal/service` | бизнес-логика: валидация, правило бюджета, отчёт, кеш |
| сборка | `ledger/internal/app` | env → подключения к БД и Redis → репозитории → сервис |
| фасад | `ledger/ledger.go` | интерфейс `Service` и фабрика `New` для Gateway |

Gateway получает сервис одной функцией и ничего не знает о хранении:

```go
svc, closeFn, err := ledger.New(ctx)
if err != nil {
	log.Fatalf("init ledger: %v", err)
}
defer closeFn()
handler := api.NewRouter(svc)
```

Проверить, что Gateway не тянет пакеты хранения напрямую:

```bash
cd gateway && go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...
# в списке нет database/sql, pgx и ledger/internal/repository/...
```

HTTP-контракты, коды ответов и формат ошибок не изменились — это проверяют
тесты из ДЗ 6 и cURL-сценарии из ДЗ 5/7. Подробная схема слоёв и зависимостей —
в [ledger/README.md](ledger/README.md).

Покрытие: `domain` — 100%, `service` — ~86%, `repository/pg` — ~88%
(с `TEST_DATABASE_URL`), `gateway/internal/api` — ~90%.
