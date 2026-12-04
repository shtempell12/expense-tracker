# Ledger

Основной сервис: траты, бюджеты, отчёты, CSV. Работает по gRPC.

- `internal/domain` модели, проверки, интерфейсы репозиториев
- `internal/repository/pg` запросы к PostgreSQL
- `internal/repository/memory` то же в памяти, для тестов
- `internal/service` логика
- `internal/cache` Redis
- `internal/grpcserver` gRPC сервер
- `internal/app` сборка сервиса из настроек
- `migrations` миграции

`service` работает только с интерфейсами из `domain` и не знает, где лежат данные.

Запуск без docker из корня проекта: `make run-ledger`.

Миграции:

```bash
goose -dir ledger/migrations postgres "$DATABASE_URL" up
goose -dir ledger/migrations postgres "$DATABASE_URL" down
goose -dir ledger/migrations postgres "$DATABASE_URL" status
```
