# Gateway

Принимает HTTP запросы, проверяет токен и вызывает ledger и auth по gRPC.
С базой напрямую не работает.

- `internal/api` обработчики, маршруты, middleware
- `internal/auth` проверка JWT
- `internal/grpcclient` подключение к сервисам
- `internal/docs` swagger

Запуск без docker из корня проекта: `make run-gateway` (ledger и auth должны быть запущены).

Список запросов и примеры в [общем README](../README.md).
