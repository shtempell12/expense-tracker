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

## ДЗ 9 — конкурентность и context

**Ledger** считает отчёт параллельно: горутина на каждую категорию,
`sync.WaitGroup`, результаты собираются без гонок после `Wait()`. Во время
расчёта работает heartbeat на `time.Ticker`. Контекст запроса пробрасывается
во все SQL-вызовы, при отмене расчёт обрывается по `ctx.Done()`. Подробнее —
в [ledger/README.md](ledger/README.md#конкурентный-расчёт-отчёта).

**Gateway**: middleware `Timeout` (`gateway/internal/api/middleware.go`)
ставит `context.WithTimeout` на каждый запрос к `/api/...`.

### Отчёт

`GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD`

```bash
curl "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
```

```json
{
  "from": "2026-11-01",
  "to": "2026-11-30",
  "total": 2250,
  "by_category": {"еда": 450, "кафе": 600, "развлечения": 0, "транспорт": 1200},
  "categories": [
    {"category": "транспорт", "spent": 1200, "limit": 2000, "percent": 60},
    {"category": "кафе", "spent": 600, "limit": 1500, "percent": 40},
    {"category": "еда", "spent": 450, "limit": 5000, "percent": 9},
    {"category": "развлечения", "spent": 0, "limit": 3000, "percent": 0}
  ]
}
```

- `by_category` — суммы трат по категориям;
- `categories` — то же подробно: лимит бюджета и процент его выполнения;
- без `from`/`to`, с датой не в формате `YYYY-MM-DD` или если `from > to` —
  **400** с описанием ошибки;
- при таймауте — **504** `{"error":"request timeout"}`.

### Таймауты запросов

| | |
|---|---|
| По умолчанию | **2 секунды** (`api.DefaultRequestTimeout`) |
| Как поменять | переменная окружения `REQUEST_TIMEOUT` (`500ms`, `5s`, ...) |
| Что вернёт API | **504 Gateway Timeout** и `{"error":"request timeout"}` |

Выбран один код — 504 — и для истёкшего дедлайна, и для отменённого
запроса. Таймаут действует на все `/api/...` эндпоинты; `/ping` его не
использует.

### Как проверить

Локальная база отвечает за миллисекунды, поэтому для наглядности есть
`REPORT_SIMULATED_DELAY` — искусственная задержка на каждую категорию
(только для демонстрации).

```bash
# нормальный таймаут: 200, в логе heartbeat
REQUEST_TIMEOUT=2s REPORT_SIMULATED_DELAY=700ms go run ./gateway
curl -i "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
```

```
report 2026-11-01..2026-11-30: cache miss
report: calculating 4 categories... 301ms
report: calculating 4 categories... 601ms
report: heartbeat stopped: done in 712ms
GET /api/reports/summary 200 719.7ms
```

```bash
# маленький таймаут: 504 через ~100 мс, расчёт обрывается
REQUEST_TIMEOUT=100ms REPORT_SIMULATED_DELAY=700ms go run ./gateway
curl -i "http://localhost:8080/api/reports/summary?from=2026-10-01&to=2026-11-30"
```

```
report 2026-10-01..2026-11-30: cache miss
report: heartbeat stopped: context deadline exceeded
report: calculation aborted: context deadline exceeded
GET /reports/summary: request aborted: context deadline exceeded
GET /api/reports/summary 504 101.8ms
```

Ответ приходит через ~100 мс, а не через 700 — горутины не ждут
задержку, тикер остановлен, сервер продолжает отвечать на другие запросы.
Если повторять запрос с тем же периодом, он может взяться из кеша Redis,
поэтому для проверки удобно менять `from`.

Тесты на это: `ledger/internal/service/report_concurrency_test.go`
(параллельность, отмена, остановка heartbeat, отсутствие утечек горутин) и
`gateway/internal/api/timeout_test.go` (504 при таймауте, middleware).

```bash
go test ./gateway/... ./ledger/... -race
```

## ДЗ 10 — пакетный импорт: каналы и worker-pool

### `POST /api/transactions/bulk?workers=N`

Тело — JSON-массив транзакций в том же формате, что и у `POST /api/transactions`.
Ledger обрабатывает их пулом из N воркеров (`jobs` → воркеры → `results` →
коллектор), подробности — в [ledger/README.md](ledger/README.md#пакетный-импорт-worker-pool).

| Параметр | По умолчанию | Ограничения |
|---|---|---|
| `workers` | 4 | от 1 до 32, иначе 400 |
| размер пакета | — | до 10 000 элементов и 5 МБ |

**Ответ 200** — даже если часть элементов отклонена:

```json
{
  "total": 5,
  "accepted": 2,
  "rejected": 3,
  "errors": [
    {"index": 1, "error": "transaction: amount must be positive, got 0.00"},
    {"index": 2, "error": "date must be in format YYYY-MM-DD, got \"10.11.2026\""},
    {"index": 3, "error": "budget exceeded: category \"еда\", limit 1000.00, spent 450.00, new 600.00"}
  ]
}
```

`index` — позиция элемента во входном массиве, ошибки отсортированы по нему.

**Другие коды:**

- **400** — тело не JSON-массив, массив пустой, неверный `workers`;
- **504** — импорт не уложился в `REQUEST_TIMEOUT` (см. ДЗ 9). В ответе
  ошибка и то, что успели сохранить:

```json
{"error": "request timeout", "partial": {"total": 5000, "accepted": 1049, "rejected": 0, "errors": []}}
```

### Примеры

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" -d '{"category":"еда","limit":1000}'

curl -X POST "http://localhost:8080/api/transactions/bulk?workers=3" \
  -H "Content-Type: application/json" \
  -d '[
    {"amount":450,"category":"еда","description":"ланч","date":"2026-11-10"},
    {"amount":0,"category":"еда","date":"2026-11-10"},
    {"amount":100,"category":"кафе","date":"10.11.2026"},
    {"amount":600,"category":"еда","date":"2026-11-11"},
    {"amount":300,"category":"транспорт","date":"2026-11-12"}
  ]'

# большой пакет из файла
curl -X POST "http://localhost:8080/api/transactions/bulk?workers=8" \
  -H "Content-Type: application/json" --data-binary @transactions.json
```

### Проверка гонок

```bash
go test ./gateway/... ./ledger/... -race
```

Что проверяют тесты (`ledger/internal/service/import_test.go`,
`gateway/internal/api/bulk_test.go`):

- сводка и индексы ошибок при частичных отказах;
- бюджет 100 и 50 транзакций по 10 через 16 воркеров — принято ровно 10
  (20 повторов);
- отмена по таймауту: частичный результат, выход за миллисекунды, горутины
  не остаются висеть;
- 504 с `partial` в Gateway.

Вручную: Gateway, собранный с `-race`, на PostgreSQL — 3000 транзакций с
`workers=8` импортировались за ~0.5 с, бюджет категории заполнился ровно до
лимита, детектор гонок ничего не нашёл. С маленьким таймаутом приходит 504, и
число `accepted` в `partial` совпадает с количеством строк в базе.

## ДЗ 11 — Docker и Docker Compose

### Что добавлено

- `gateway/Dockerfile` — двухэтапная сборка: `golang:1.26-alpine` (builder,
  `CGO_ENABLED=0 go build -ldflags "-s -w"`) → `alpine` (runner). Образ ~39 МБ.
- `ledger/Dockerfile` — так же, собирает `cmd/ledger`. В compose пока не
  запускается: ledger подключён к gateway как библиотека (отдельный контейнер —
  в ДЗ 12).
- `docker-compose.yml` — сервисы `db` (postgres, том `pgdata`, healthcheck
  `pg_isready`), `redis` (кэш отчётов, healthcheck `redis-cli ping`) и `gateway`
  (сборка из `./gateway`, порт `8080:8080`, `depends_on` с
  `condition: service_healthy`, healthcheck `wget -qO- http://localhost:8080/ping`).

Gateway подключает модуль ledger через `replace ../ledger`, поэтому папка
`ledger` передаётся в сборку вторым контекстом (`additional_contexts` в compose,
`--build-context` в `docker build`). Внутри сети compose база доступна по имени
хоста `db`, Redis — по имени `redis`.

### Переменные окружения

| Переменная | Где | По умолчанию | Зачем |
|---|---|---|---|
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | db, gateway | `postgres` / `postgres` / `cashapp` | пользователь, пароль и база |
| `DB_HOST_PORT` | db | `5432` | порт базы на хосте (для миграций) |
| `GATEWAY_PORT` | gateway | `8080` | порт gateway на хосте |
| `DATABASE_URL` | gateway | `postgres://postgres:postgres@db:5432/cashapp?sslmode=disable` | собирается в compose из переменных выше |
| `REDIS_ADDR` | gateway | `redis:6379` | адрес Redis |
| `REQUEST_TIMEOUT` | gateway | `2s` | таймаут запроса к `/api/...` |

Переменные можно положить в `.env` рядом с `docker-compose.yml`, compose
подхватит их сам.

### Сборка образов по отдельности

```bash
docker build --build-context ledger=./ledger -t expense-gateway ./gateway
docker build -t expense-ledger ./ledger

# gateway без compose (нужна живая база, здесь — Postgres на хосте)
docker run --rm -p 8080:8080 \
  -e DATABASE_URL="postgres://postgres:postgres@host.docker.internal:5432/cashapp?sslmode=disable" \
  expense-gateway
curl localhost:8080/ping   # {"message":"pong"}
```

### Запуск стенда

```bash
# 1. база; ждём, пока статус станет healthy
docker compose up -d db
docker compose ps

# 2. миграции Goose с хоста через проброшенный порт
goose -dir ledger/migrations postgres \
  "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" up

# 3. gateway (redis поднимется сам по depends_on)
docker compose up -d --build gateway
docker compose ps        # db, redis, gateway — (healthy)
docker compose logs -f gateway
```

Если порт 5432 на машине занят, базу можно пробросить на другой:
`DB_HOST_PORT=5434 docker compose up -d db`, и в строке для goose указать
`localhost:5434`.

### Остановка

```bash
docker compose stop        # остановить, данные остаются
docker compose down        # удалить контейнеры, том pgdata остаётся
docker compose down -v     # удалить вместе с данными
```

### Быстрая проверка

```bash
curl localhost:8080/ping

curl -X POST localhost:8080/api/budgets -d '{"category":"еда","limit":5000}'
curl localhost:8080/api/budgets

curl -X POST localhost:8080/api/transactions \
  -d '{"amount":450,"category":"еда","description":"обед","date":"2026-12-01"}'
curl localhost:8080/api/transactions

curl -X POST localhost:8080/api/transactions/bulk \
  -d '[{"amount":100,"category":"транспорт","date":"2026-12-01"},{"amount":-5,"category":"еда","date":"2026-12-01"}]'

curl -i "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31"

# изнутри контейнера
docker compose exec gateway wget -qO- http://localhost:8080/ping
docker compose exec db psql -U postgres -d cashapp -c "select * from expenses"
```
