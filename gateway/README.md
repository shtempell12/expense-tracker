# Gateway

HTTP-шлюз. Принимает JSON-запросы, валидирует их и вызывает Ledger.
Пока Ledger подключён как Go-пакет (в следующих ДЗ — по gRPC), поэтому при
старте Gateway вызывает `ledger.Init` и использует те же переменные окружения,
что и Ledger (`DATABASE_URL`, `REDIS_ADDR`, ...).

Контракты эндпоинтов не изменились с ДЗ 5 — поменялось только то, что данные
теперь лежат в PostgreSQL. Добавлен отчёт `GET /api/reports/summary`.

## Запуск

```bash
cd gateway
DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" \
REDIS_ADDR=localhost:6379 \
go run .
```

Порт — `8080` (можно поменять через `HTTP_PORT`).

## Эндпоинты

| Метод | Путь | Коды |
|---|---|---|
| GET | `/ping` | 200 |
| POST | `/api/transactions` | 201, 400, 409, 500 |
| GET | `/api/transactions` | 200 |
| POST | `/api/budgets` | 201, 400, 500 |
| GET | `/api/budgets` | 200 |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | 200, 400, 500 |

Примеры cURL — в корневом [README](../README.md).
