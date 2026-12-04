# Система аналитики личных трат (expense-tracker)

**Автор:** Марат Кубатаев

Микросервисное приложение для учёта и анализа личных финансов: траты и бюджеты
по категориям, проверка лимитов, отчёты за период, импорт и экспорт CSV,
Google Таблицы как интерфейс. Gateway (HTTP, JWT) → Ledger (gRPC, бизнес-логика)
→ PostgreSQL + Redis, Auth (gRPC) выдаёт JWT. Всё разворачивается через Docker Compose.

```
Google Таблица / curl / Swagger UI
            │ HTTP + JWT
            ▼
   gateway :8080 ── проверка JWT, DTO, коды ошибок
     │gRPC          │gRPC
     ▼              ▼
 ledger :50051    auth :50052 ── регистрация, логин, JWT
  │       │         │
  ▼       ▼         ▼
 Redis  PostgreSQL ◄┘  (транзакции, бюджеты, пользователи)
 (кеш)
```

### Структура репозитория

| Путь | Что там |
|---|---|
| `gateway/` | HTTP API: роутер, middleware (логи, таймаут, JWT), DTO, gRPC-клиенты, Swagger |
| `ledger/` | бизнес-сервис: domain → repository (pg, memory) → service → grpcserver; миграции Goose |
| `auth/` | регистрация и логин, bcrypt, выпуск JWT; свои миграции |
| `proto/` | gRPC-контракты `ledger/v1`, `auth/v1` |
| `sheets/Code.gs` | Google Apps Script для таблицы-интерфейса |
| `docker-compose.yml`, `Makefile`, `.env.example` | развёртывание и управление |
| `gateway/README_DEPLOY.md` | запуск на виртуальной машине |
| `examples/bank.csv` | пример CSV-выгрузки для импорта |

### Соответствие критериям итогового проекта

| Критерий | Где смотреть |
|---|---|
| Репозиторий и запуск | «Быстрый старт», `docker-compose.yml`, `.env.example`, Swagger `/docs` |
| Базовое API | `gateway/internal/api`, раздел ДЗ 4 |
| PostgreSQL + миграции | `ledger/migrations`, `auth/migrations`, разделы ДЗ 7, 11 |
| Бизнес-правило, отчёт, CSV-экспорт | 409 при превышении бюджета, `GET /api/reports/summary`, `GET /api/transactions/export.csv` |
| Тестирование | `make test`, `cover.out`, раздел «Тесты и покрытие» в конце |
| Redis-кеш отчёта | раздел «Redis (NoSQL)» в конце, заголовок `X-Cache` |
| gRPC-разделение | `proto/`, `ledger/internal/grpcserver`, раздел ДЗ 12 |
| JWT-авторизация | `auth/`, `gateway/internal/auth`, раздел «JWT-авторизация» |
| Google Таблицы | `sheets/Code.gs`, раздел «Google Таблицы», [пример таблицы](https://docs.google.com/spreadsheets/d/15xHz4Yb9rEintNG7tddhFR2yCwZT46zojkYjlPmDWWo/edit?usp=sharing), [видео](https://drive.google.com/drive/folders/1JMpAsAYRyjayDjoA_xkCncILUw-LNZnj?usp=sharing) |
| CSV-импорт и bulk | `POST /api/transactions/import.csv`, `POST /api/transactions/bulk` (ДЗ 10) |

## Быстрый старт

```bash
cp .env.example .env     # заполнить значения
make migrate-up          # поднять db в compose и применить миграции Goose
make compose-up          # поднять db + redis + ledger + auth + gateway
# проверки:
curl http://localhost:8080/ping
curl http://localhost:8080/ready

# все /api/... кроме /api/auth/* требуют JWT
curl -X POST localhost:8080/api/auth/register -d '{"email":"me@example.com","password":"secret123"}'
TOKEN=$(curl -s -X POST localhost:8080/api/auth/login \
  -d '{"email":"me@example.com","password":"secret123"}' | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/transactions
```

> В разделах ДЗ 1–12 ниже примеры curl написаны без токена, на тот момент
> авторизации ещё не было. Сейчас к каждому запросу `/api/...` нужно добавить
> `-H "Authorization: Bearer $TOKEN"`, иначе придёт 401.

**Документация API (Swagger UI): http://localhost:8080/docs**, спецификация
OpenAPI 3 — [`gateway/internal/docs/openapi.yaml`](gateway/internal/docs/openapi.yaml)
(также отдаётся по `/docs/openapi.yaml`).

Подробности — в разделе [ДЗ 12](#дз-12--grpc-makefile-env).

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

В ДЗ 11 gateway подключал модуль ledger через `replace ../ledger`, и папка
`ledger` передавалась в сборку вторым контекстом. С ДЗ 12 gateway ходит в
Ledger по gRPC, и это больше не нужно — команды ниже обновлены. Внутри сети
compose база доступна по имени хоста `db`, Redis — по имени `redis`.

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
docker build -t expense-gateway ./gateway
docker build -t expense-ledger ./ledger

# gateway без compose (с ДЗ 12 ему нужен не Postgres, а Ledger;
# /ping отвечает и без него, /ready покажет 503)
docker run --rm -p 8080:8080 \
  -e LEDGER_ADDR=host.docker.internal:50051 \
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

## ДЗ 12 — gRPC, Makefile, env

### Что поменялось

```
HTTP-клиент ──► gateway :8080 ──gRPC──► ledger :50051 ──► PostgreSQL
                (DTO, коды)             (сервис ДЗ 8–10)   └► Redis (кеш)
```

- **Ledger — отдельный процесс с gRPC-сервером** (`ledger/cmd/ledger`,
  `ledger/internal/grpcserver`). Сервер переводит protobuf в доменные типы и
  вызывает тот же слой сервиса: валидация и бюджет, worker-pool импорта,
  конкурентный отчёт. Домен, сервис и репозитории не менялись.
- **Gateway — gRPC-клиент** (`gateway/internal/ledgerclient`). Все HTTP-эндпоинты
  вызывают Ledger по gRPC, контекст с таймаутом из middleware доходит до Ledger как
  gRPC deadline. Gateway больше не зависит от модуля ledger: в `gateway/go.mod`
  нет `replace`, импортируется только свой сгенерированный пакет `gateway/ledger/v1`.
  Наружу HTTP-контракты те же.
- **`GET /ready`** — готовность: 200, если Ledger отвечает на gRPC health check,
  иначе 503. `/ping` только показывает, что процесс жив.
- **Корректное завершение.** По SIGTERM/SIGINT gateway сразу отвечает 503 на
  `/ready`, перестаёт принимать соединения и доделывает текущие запросы
  (`http.Server.Shutdown`, до 10 с), потом закрывает gRPC-соединение. Ledger
  переводит health в NOT_SERVING и делает `GracefulStop` (активные вызовы
  доделываются, по истечении 10 с — `Stop`), потом закрывает БД и Redis.
- **Миграции** вшиты в бинарь ledger (`ledger migrate up|down|status`). В compose
  это одноразовый сервис `migrate`, ledger стартует только после его успешного
  завершения. `make migrate-up` делает то же с хоста через goose.
- **Makefile** и **`.env`** — вся конфигурация через переменные окружения.

### gRPC-контракт

`proto/ledger/v1/ledger.proto`, сервис `LedgerService`:

| Метод | Запрос → ответ | HTTP |
|---|---|---|
| `AddTransaction` | `CreateTransactionRequest` → `Transaction` | `POST /api/transactions` |
| `ListTransactions` | `google.protobuf.Empty` → `ListTransactionsResponse` | `GET /api/transactions` |
| `SetBudget` | `CreateBudgetRequest` → `Budget` | `POST /api/budgets` |
| `ListBudgets` | `google.protobuf.Empty` → `ListBudgetsResponse` | `GET /api/budgets` |
| `GetReportSummary` | `ReportSummaryRequest{from,to}` → `ReportSummaryResponse{totals map<string,double>, ...}` | `GET /api/reports/summary` |
| `ImportTransactions` | `ImportTransactionsRequest` → `ImportTransactionsResponse` | `POST /api/transactions/bulk` |

Даты передаются строкой `YYYY-MM-DD`, суммы — `double`. В `ReportSummaryResponse`
есть `from_cache`, по нему gateway ставит `X-Cache: HIT/MISS`. При таймауте
импорта Ledger возвращает `DeadlineExceeded`, а то, что успел импортировать,
кладёт в details статуса. Gateway отдаёт это как 504 с `partial`.

### Генерация кода

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
# protoc: brew install protobuf  /  apt install protobuf-compiler

make proto
```

`make proto` запускает `protoc` два раза — в пакет ledger и в пакет gateway:

```bash
protoc -I ./proto \
  --go_out=./ledger --go_opt=paths=source_relative \
  --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative \
  proto/ledger/v1/ledger.proto

protoc -I ./proto \
  --go_out=./gateway --go_opt=paths=source_relative \
  --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
  proto/ledger/v1/ledger.proto
```

Код появляется в `ledger/ledger/v1` и `gateway/ledger/v1`, он закоммичен.

### Ошибки: домен → gRPC → HTTP

| Ошибка в Ledger | gRPC-код | HTTP |
|---|---|---|
| неверные данные (сумма, категория, дата, лимит, период, workers) | `InvalidArgument` | 400 |
| превышен бюджет | `FailedPrecondition` (`Aborted` тоже → 409) | 409 |
| истёк таймаут запроса | `DeadlineExceeded` (и `Canceled`) | 504 |
| всё остальное (БД, Ledger недоступен, ...) | `Internal`, `Unavailable`, ... | 500 |

Текст внутренних ошибок наружу не уходит: клиент видит `{"error":"internal error"}`,
подробности пишутся в лог.

### Переменные окружения

Всё задаётся в `.env` (шаблон — `.env.example`). Его читают `docker compose`
и `make`.

| Переменная | Кто читает | По умолчанию | Зачем |
|---|---|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | compose (db, ledger, migrate) | `postgres`, `postgres`, `cashapp` | база в compose; из них же собирается DSN ledger `...@db:5432/...` |
| `DB_HOST_PORT` | compose | `5432` | порт базы на хосте |
| `DATABASE_URL` | make migrate-*, ledger локально | `postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable` | DSN с хоста, порт = `DB_HOST_PORT` |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | ledger | `localhost:6379`, `0`, — | Redis (в compose — `redis:6379`) |
| `GRPC_PORT` | ledger, compose | `50051` | порт gRPC-сервера (слушает `0.0.0.0`) |
| `LEDGER_ADDR` | gateway | `localhost:50051` | адрес Ledger (в compose — `ledger:50051`) |
| `AUTH_ADDR` | gateway | `localhost:50052` | адрес Auth (в compose — `auth:50052`) |
| `AUTH_GRPC_PORT` | auth, compose | `50052` | порт gRPC-сервера Auth |
| `JWT_SECRET` | auth, gateway | — (обязательна) | секрет подписи JWT, ≥ 32 символов |
| `JWT_TTL` | auth | `24h` | срок жизни токена |
| `HTTP_PORT` | gateway | `8080` | порт HTTP внутри процесса/контейнера |
| `GATEWAY_PORT` | compose | `8080` | порт gateway на хосте |
| `REQUEST_TIMEOUT` | gateway | `2s` | таймаут на каждый `/api/...` запрос, он же gRPC deadline |
| `BUDGETS_FILE` | ledger | — | загрузить бюджеты из JSON при старте (в образе `/app/budgets.json`) |
| `REPORT_SIMULATED_DELAY` | ledger | — | задержка расчёта категории, только для демо 504 |

Внутри compose `DATABASE_URL`, `REDIS_ADDR` и `LEDGER_ADDR` собираются из имён
сервисов, поэтому значения `localhost` из `.env` контейнерам не мешают.

### Makefile

| Цель | Что делает |
|---|---|
| `make build` | собрать `bin/ledger` и `bin/gateway` |
| `make test` | `go test ./...` в обоих модулях |
| `make proto` | сгенерировать gRPC-код в ledger и gateway |
| `make migrate-up` | поднять `db` в compose, дождаться healthy и применить миграции goose по `DATABASE_URL` |
| `make migrate-down` | откатить последнюю миграцию |
| `make compose-up` | `docker compose up -d --build --wait` — весь стенд, ждёт healthy |
| `make compose-down` | остановить и удалить контейнеры (том с данными остаётся) |
| `make logs` | поток логов gateway, ledger и db |
| `make run-ledger`, `make run-gateway` | запуск без docker (`go run`) |

### Запуск по шагам

```bash
cp .env.example .env
make migrate-up                 # db + миграции
docker compose up -d ledger     # лог: ledger: gRPC server listening on 0.0.0.0:50051
docker compose up -d gateway    # лог: gateway: connected to ledger at ledger:50051
docker compose ps               # db, redis, ledger, gateway — (healthy), migrate — Exited (0)
make logs
```

Или одной командой: `make compose-up`. Миграции применит сервис `migrate`.

Без docker (Postgres и Redis уже запущены, `.env` смотрит на них):

```bash
make run-ledger      # в одном терминале
make run-gateway     # в другом
```

### Проверка

```bash
curl localhost:8080/ping       # {"message":"pong"}
curl localhost:8080/ready      # {"status":"ready"}

curl -X POST localhost:8080/api/budgets -d '{"category":"еда","limit":1000}'     # 201
curl localhost:8080/api/budgets

curl -X POST localhost:8080/api/transactions \
  -d '{"amount":450,"category":"еда","description":"обед","date":"2026-12-01"}'   # 201
curl localhost:8080/api/transactions

curl -X POST "localhost:8080/api/transactions/bulk?workers=4" \
  -d '[{"amount":100,"category":"транспорт","date":"2026-12-01"},{"amount":0,"category":"кафе"}]'

curl -i "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31"     # X-Cache: MISS, потом HIT

# что запросы реально идут через gRPC — видно в логе ledger:
docker compose logs ledger | grep "grpc /"
# grpc /ledger.v1.LedgerService/AddTransaction OK 2.1ms
```

Коды ошибок:

```bash
# 400 — InvalidArgument
curl -i -X POST localhost:8080/api/transactions -d '{"amount":-1,"category":"еда"}'
# 409 — FailedPrecondition (лимит 1000, уже потрачено 450)
curl -i -X POST localhost:8080/api/transactions -d '{"amount":700,"category":"еда"}'
# 504 — DeadlineExceeded: отчёт считается дольше REQUEST_TIMEOUT
REPORT_SIMULATED_DELAY=3s docker compose up -d --wait ledger
curl -i "localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
docker compose up -d --wait ledger
# 500 и /ready → 503: Ledger остановлен
docker compose stop ledger
curl -i localhost:8080/api/budgets
curl -i localhost:8080/ready
docker compose start ledger
```

Проверено на стенде: все эндпоинты отвечают, данные пишутся в базу. Bulk на
10000 элементов с `REQUEST_TIMEOUT=300ms` вернул 504 с `partial.accepted = 2101`,
и в базе ровно 2101 строка.

Сервис можно смотреть через grpcurl, на сервере включено reflection. Для этого
порт надо пробросить, в compose он закрыт:

```bash
grpcurl -plaintext localhost:50051 list
grpcurl -plaintext -d '{"from":"2026-12-01","to":"2026-12-31"}' localhost:50051 ledger.v1.LedgerService/GetReportSummary
```

### Тесты

```bash
make test
# или с детектором гонок
cd ledger && go test -race ./... && cd ../gateway && go test -race ./...
```

- `ledger/internal/grpcserver` — настоящий gRPC через `bufconn` поверх
  in-memory сервиса. Проверяются все методы, перевод ошибок в коды, частичный
  результат импорта в details при таймауте. Покрытие 95.8%.
- `gateway/internal/api` — gateway с настоящим gRPC-клиентом против фейкового
  Ledger на `bufconn`. Проверяются HTTP-контракты, маппинг каждого gRPC-кода в
  HTTP-статус на каждом эндпоинте, дедлайн доходит до Ledger, `/ready`, 504 с
  `partial`. Покрытие 98.4%.

Развёртывание на виртуальной машине — [gateway/README_DEPLOY.md](gateway/README_DEPLOY.md).

## Итоговый проект: CSV-импорт и экспорт

Разбор и формирование CSV — в слое сервиса Ledger (`ledger/internal/service/csv.go`).
Gateway только принимает файл и отдаёт результат. gRPC-методы:
`ExportTransactionsCSV` и `ImportTransactionsCSV`.

### Экспорт — `GET /api/transactions/export.csv?from=YYYY-MM-DD&to=YYYY-MM-DD`

`from` и `to` необязательные. Ответ — файл `text/csv`, транзакции по
возрастанию даты, в заголовке `X-Rows` — число строк.

```bash
curl -OJ "localhost:8080/api/transactions/export.csv?from=2026-12-01&to=2026-12-31"
# id,date,category,amount,description
# 2,2026-12-01,транспорт,62.00,метро
```

### Импорт — `POST /api/transactions/import.csv?workers=N`

Файл можно прислать формой (`-F file=@...`) или телом (`Content-Type: text/csv`),
максимум 8 МБ и 10000 строк. Строки импортируются через тот же worker-pool, что и
`/bulk`: с проверкой бюджета, без гонок, с отменой по таймауту (504 и `partial`).

Формат:

- первая строка — заголовок, нужны колонки `date`, `category`, `amount`,
  `description` необязательна. Порядок любой, можно по-русски: `Дата;Категория;Сумма;Описание`;
- разделитель `,`, `;` или табуляция (определяется по заголовку);
- дата `YYYY-MM-DD` или `DD.MM.YYYY`, сумма `1250.40`, `1 250,40`;
- файл экспорта можно загрузить обратно, колонка `id` игнорируется.

Плохие строки не останавливают импорт. Каждая попадает в `errors` с номером
строки файла (заголовок — строка 1). Ошибка всего файла (нет нужных колонок,
нет данных) → 400.

```bash
curl -F "file=@examples/bank.csv" "localhost:8080/api/transactions/import.csv?workers=4"
```

```json
{"total":6,"accepted":2,"rejected":4,"errors":[
  {"line":2,"error":"budget exceeded: category \"еда\", limit 1000.00, spent 0.00, new 1250.40"},
  {"line":5,"error":"amount must be a number, got \"abc\""},
  {"line":6,"error":"date must be YYYY-MM-DD or DD.MM.YYYY, got \"31.13.2026\""},
  {"line":7,"error":"transaction: amount must be positive, got -300.00"}]}
```

`examples/bank.csv` — пример выгрузки банка с ошибками в нескольких строках.

## Итоговый проект: JWT-авторизация (сервис Auth)

```
POST /api/auth/register ─┐
POST /api/auth/login ────┴─► gateway ──gRPC──► auth :50052 ──► PostgreSQL (users)
                                                 │ подписывает JWT (HS256, JWT_SECRET)
GET/POST /api/... + Bearer ─► gateway: RequireAuth проверяет подпись, iss, exp ──► ledger
```

- **Auth** (`auth/`) — отдельный gRPC-сервис со слоями domain → repository
  (pg, memory) → service → grpcserver, как в Ledger.
  - Регистрация: email приводится к нижнему регистру и проверяется, пароль от 8
    до 72 символов, хранится в **bcrypt**.
  - Логин выдаёт JWT: `sub` — id пользователя, `email`, `iss=expense-tracker-auth`,
    `exp` через `JWT_TTL`.
  - Неверный email и неверный пароль снаружи неразличимы: одна ошибка и одно
    время ответа.
  - Таблица `users` создаётся миграцией Auth со своей таблицей версий
    `auth_goose_db_version`, поэтому она не мешает миграциям Ledger в той же базе.
- **Gateway** проверяет токен у себя (`gateway/internal/auth`, middleware
  `RequireAuth`), без похода в Auth на каждый запрос.
  - Принимается только HS256 с нашим секретом, `alg=none` и другие алгоритмы
    отклоняются.
  - Проверяются издатель и срок действия, допуск на рассинхрон часов — 30 с.
- **Защищено** всё под `/api/`, кроме `/api/auth/register` и `/api/auth/login`.
  Без авторизации доступны только `/ping`, `/ready` и `/docs`.
- **Секреты из env.** `JWT_SECRET` (общий для auth и gateway, минимум 32 символа)
  и `JWT_TTL`. Без секрета или с коротким секретом сервисы не стартуют, compose
  тоже не поднимется (`${JWT_SECRET:?...}`). Для сервера: `openssl rand -hex 32`.

| Ситуация | Код |
|---|---|
| регистрация ок | 201 `{"id":1,"email":"..."}` |
| логин ок | 200 `{"access_token":"...","token_type":"Bearer","expires_in":86400}` |
| неверный email / короткий пароль | 400 |
| email уже занят | 409 (gRPC `AlreadyExists`) |
| неверный логин или пароль | 401 (gRPC `Unauthenticated`) |
| нет заголовка / не Bearer | 401 `missing bearer token...` |
| подпись не сходится, чужой секрет, `alg=none` | 401 `invalid token` |
| токен просрочен | 401 `token expired` |

### Пример вызова защищённого API

```bash
curl -X POST localhost:8080/api/auth/register \
  -d '{"email":"me@example.com","password":"secret123"}'
# {"id":1,"email":"me@example.com"}

curl -X POST localhost:8080/api/auth/login \
  -d '{"email":"me@example.com","password":"secret123"}'
# {"access_token":"eyJhbGciOiJIUzI1NiIs...","token_type":"Bearer","expires_in":86400}

TOKEN=eyJhbGciOiJIUzI1NiIs...

curl localhost:8080/api/budgets
# 401 {"error":"missing bearer token: use header Authorization: Bearer <token> from POST /api/auth/login"}

curl -H "Authorization: Bearer $TOKEN" -X POST localhost:8080/api/budgets \
  -d '{"category":"еда","limit":5000}'
# 201 {"category":"еда","limit":5000}

curl -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31"
```

Данные общие для всех пользователей: токен открывает доступ к API, но траты и
бюджеты не делятся по пользователям.

## Итоговый проект: Swagger / OpenAPI

- Спецификация: [`gateway/internal/docs/openapi.yaml`](gateway/internal/docs/openapi.yaml)
  (OpenAPI 3.0.3). Описаны все эндпоинты, схемы запросов и ответов, коды ошибок,
  авторизация `bearerAuth`.
- Файл вшит в бинарь gateway (`go:embed`) и отдаётся без авторизации:
  - `GET /docs` — Swagger UI (скрипты UI грузятся с unpkg);
  - `GET /docs/openapi.yaml` — сама спецификация.
- Как пользоваться: открыть http://localhost:8080/docs, выполнить
  `POST /api/auth/login`, нажать **Authorize** и вставить `access_token`.
  После этого запросы можно отправлять прямо со страницы.
- Тест `TestOpenAPISpecMatchesRouter` следит, чтобы документация не разошлась с
  кодом: каждый маршрут роутера описан, лишних путей нет, все `$ref` ведут на
  существующие схемы.

## Итоговый проект: Google Таблицы (UI)

Таблица — основной интерфейс. Пользователь вносит траты и бюджеты прямо в
листы, скрипт Google Apps Script отправляет их в публичный API gateway и
заполняет лист отчёта. Код скрипта — [`sheets/Code.gs`](sheets/Code.gs).

```
Google Таблица ──Apps Script (UrlFetchApp)──► https://xxxx.trycloudflare.com ──► gateway :8080 ──► ledger / auth
```

### Что умеет (меню «Траты»)

| Пункт меню | Что делает | API |
|---|---|---|
| Настроить подключение | спрашивает адрес API, email и пароль; если пользователя нет — регистрирует; получает JWT | `POST /api/auth/register`, `POST /api/auth/login` |
| Подготовить листы | создаёт листы «Транзакции», «Бюджеты», «Отчёт», «Из системы» | — |
| Отправить новые транзакции | все строки «Транзакций» с пустым «Статусом» одним запросом; в «Статус» пишется `✓ сохранено` или причина отказа (бюджет, дата, сумма) | `POST /api/transactions/bulk` |
| Отправить бюджеты | лимиты по категориям (upsert) | `POST /api/budgets` |
| Отчёт за текущий месяц / за период | лист «Отчёт»: итог, траты по категориям, бюджет, % выполнения, остаток, подсветка (≥ 80% — жёлтый, превышен — красный), круговая диаграмма | `GET /api/reports/summary` |
| Загрузить все траты из системы | лист «Из системы» | `GET /api/transactions` |
| Включить автоотправку при вводе | устанавливаемый onEdit-триггер: как только в строке заполнены дата, категория и сумма, она сама уходит в API | `POST /api/transactions` |

Токен хранится в свойствах пользователя скрипта (`PropertiesService`). При
ответе 401 (токен истёк) скрипт сам логинится заново и повторяет запрос.

Формат листа «Транзакции»: `Дата | Категория | Сумма | Описание | Статус`.
Дата — ячейка-дата или текст `YYYY-MM-DD` / `DD.MM.YYYY`, сумма — число,
`1 250,40` тоже подходит.

### Подключение по шагам

1. Поднять стенд и открыть его наружу:

   ```bash
   make compose-up
   make tunnel        # → публичный адрес API: https://xxxx.trycloudflare.com
   curl https://xxxx.trycloudflare.com/ping
   ```

   Если `make tunnel` не даёт рабочий адрес (в логах `docker compose logs tunnel`
   есть `TLS handshake with edge error` — у некоторых провайдеров cloudflared
   блокируется), используйте запасной туннель Pinggy по SSH (порт 443, без регистрации):

   ```bash
   make tunnel-ssh    # → https://xxxx.free.pinggy.net
   curl https://xxxx.free.pinggy.net/ping
   ```

   Он работает, пока команда запущена в терминале (Ctrl+C — остановить).
   Бесплатный туннель живёт 60 минут: после этого запустите заново и обновите
   адрес в таблице через «Настроить подключение».

   Основной туннель — Cloudflare Quick Tunnel (сервис `tunnel` в compose, профиль
   `public`). Регистрация не нужна, адрес меняется при каждом запуске. Узнать
   текущий адрес: `make tunnel-url`, остановить: `make tunnel-down`. На VM с
   публичным IP туннель не нужен, подойдёт `http://<VM_IP>:8080`
   ([gateway/README_DEPLOY.md](gateway/README_DEPLOY.md)).

2. Создать Google Таблицу → **Расширения → Apps Script**. Вставить содержимое
   [`sheets/Code.gs`](sheets/Code.gs) вместо `Code.gs` и сохранить.
3. Обновить страницу таблицы — появится меню **Траты**.
4. **Траты → 1. Настроить подключение**. Google попросит разрешения (доступ к
   таблице и внешним запросам) — разрешить. Ввести адрес из шага 1, email и
   пароль (от 8 символов).
5. **Траты → 2. Подготовить листы**.
6. Заполнить «Бюджеты» → **Отправить бюджеты**.
7. Внести траты на лист «Транзакции» → **Отправить новые транзакции** (или
   включить автоотправку).
8. **Траты → Отчёт за текущий месяц** → лист «Отчёт» с итогами и диаграммой.

### Демонстрация сценария

1. Бюджеты: еда 5000, кафе 2000, транспорт 1500. «Отправить бюджеты», в статусе `✓ сохранён`.
2. Семь трат за декабрь, «Отправить новые транзакции». Пять сохранились, две нет:
   одна трата в кафе не влезла в бюджет (`budget exceeded`), у другой дата в будущем.
   Отклоненные строки в базу не попали.
3. «Отчёт за текущий месяц»: итог 3850, траты по категориям, процент бюджета и диаграмма.

- Пример таблицы: [Аналитика трат](https://docs.google.com/spreadsheets/d/15xHz4Yb9rEintNG7tddhFR2yCwZT46zojkYjlPmDWWo/edit?usp=sharing)
- Видео с демонстрацией: [папка на Google Диске](https://drive.google.com/drive/folders/1JMpAsAYRyjayDjoA_xkCncILUw-LNZnj?usp=sharing)

## Redis (NoSQL)

Redis — кеш в сервисе Ledger. Подключение: `ledger/internal/cache/cache.go`
(`github.com/redis/go-redis/v9`), использование: `ledger/internal/service`.

| Ключ | Что лежит | TTL | Когда сбрасывается |
|---|---|---|---|
| `report:summary:<from>:<to>` | JSON готового отчёта за период | 30 с | новая трата, импорт, изменение бюджета (удаление по префиксу через `SCAN`) |
| `budgets:all` | JSON списка бюджетов | 30 с | изменение бюджета |

- Если Redis недоступен, Ledger работает без кеша: в логе
  `redis unavailable, cache disabled`, запросы идут в PostgreSQL.
- Попадание и промах видны и в логах (`report 2026-12-01..2026-12-31: cache hit/miss`,
  `budgets: cache hit/miss`), и в ответе (`X-Cache: HIT | MISS`).

```bash
curl -si -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31" | grep X-Cache   # MISS
curl -si -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31" | grep X-Cache   # HIT
docker compose logs ledger | grep cache
docker compose exec redis redis-cli --scan --pattern 'report:*'
docker compose exec redis redis-cli TTL report:summary:2026-12-01:2026-12-31
```

## Тесты и покрытие

```bash
make test     # go test ./... во всех сервисах
make cover    # cover.out + cover.html, итог в консоли
# с интеграционными тестами PostgreSQL (таблицы тестовой базы очищаются):
TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable make cover
```

Все тесты гоняются с `-race`. `cover.out` в репозитории сгенерирован так (с
PostgreSQL), общее покрытие без сгенерированного gRPC-кода — 83.9%.

| Пакет | Что проверяется | Покрытие |
|---|---|---|
| `ledger/internal/domain` | table-driven валидация транзакций и бюджетов | 100% |
| `ledger/internal/service` | бюджет, отчёт (конкурентный расчёт, отмена, утечки горутин), кеш hit/miss, worker-pool без гонок, CSV | 93% |
| `ledger/internal/repository/pg` | SQL против настоящего PostgreSQL | 89% |
| `ledger/internal/grpcserver` | все gRPC-методы через bufconn, маппинг ошибок в коды | 98% |
| `auth/...` | валидация, bcrypt, JWT, коды gRPC, SQL | 88–100% |
| `gateway/internal/api` | HTTP-хендлеры против фейковых Ledger/Auth: коды, JSON-ошибки, JWT на каждом эндпоинте, gRPC→HTTP, таймауты, CSV, спецификация = роутер | 99% |
| `gateway/internal/auth` | проверка JWT: подпись, `alg=none`, истёкший, чужой секрет | 100% |
