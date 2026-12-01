# Gateway

HTTP-шлюз. Принимает JSON-запросы, валидирует их и вызывает сервис Ledger.

## Как инициализируется сервис

Gateway не знает про базу данных: в `main.go` он получает готовый сервис
из фабрики Ledger и передаёт его в конструктор обработчиков.

```go
svc, closeFn, err := ledger.New(ctx) // env → PostgreSQL + Redis → репозитории → сервис
if err != nil {
	log.Fatalf("init ledger: %v", err)
}
defer closeFn()

srv := &http.Server{Addr: ":8080", Handler: api.NewRouter(svc)}
```

Обработчики (`internal/api/handlers.go`) — методы структуры `Handlers`, в
которой лежит только интерфейс `ledger.Service`. Gateway не импортирует
`database/sql`, pgx и пакеты `repository/*`. В тестах вместо настоящего
сервиса передаётся `ledger.NewInMemory()`.

Переменные окружения те же, что у Ledger (`DATABASE_URL`, `REDIS_ADDR`, ...),
потому что фабрика читает их сама.

Контракты эндпоинтов не изменились с ДЗ 5. В ДЗ 7 добавлен отчёт
`GET /api/reports/summary`.

## Запуск

```bash
cd gateway
DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" \
REDIS_ADDR=localhost:6379 \
go run .
```

Порт — `8080` (можно поменять через `HTTP_PORT`), таймаут запроса —
`REQUEST_TIMEOUT` (по умолчанию `2s`).

## Эндпоинты

| Метод | Путь | Коды |
|---|---|---|
| GET | `/ping` | 200 |
| POST | `/api/transactions` | 201, 400, 409, 500 |
| GET | `/api/transactions` | 200 |
| POST | `/api/transactions/bulk?workers=N` | 200, 400, 504 |
| POST | `/api/budgets` | 201, 400, 500 |
| GET | `/api/budgets` | 200 |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | 200, 400, 500, 504 |

Любой `/api/...` запрос может вернуть **504** `{"error":"request timeout"}`,
если не уложился в `REQUEST_TIMEOUT` (по умолчанию 2s).

Примеры cURL — в корневом [README](../README.md).
