# Система аналитики личных трат

Автор: Марат Кубатаев

Итоговый проект по курсу Go. Приложение для учёта личных трат: можно добавлять
траты, ставить бюджеты по категориям, смотреть отчёт за период, загружать и
выгружать CSV. Работать можно через HTTP API или через Google Таблицу.

- [Пример таблицы](https://docs.google.com/spreadsheets/d/15xHz4Yb9rEintNG7tddhFR2yCwZT46zojkYjlPmDWWo/edit?usp=sharing)
- [Видео с демонстрацией](https://drive.google.com/drive/folders/1JMpAsAYRyjayDjoA_xkCncILUw-LNZnj?usp=sharing)

## Из чего состоит

```
таблица / curl -> gateway (HTTP) -> ledger (gRPC) -> PostgreSQL, Redis
                                 -> auth (gRPC)   -> PostgreSQL
```

- `gateway` принимает HTTP запросы, проверяет JWT и вызывает остальные сервисы
- `ledger` хранит траты и бюджеты, считает отчёты, работает с CSV
- `auth` отвечает за регистрацию и логин, выдаёт токен
- `proto` описание gRPC
- `sheets` скрипт для Google Таблицы
- `hello` первое домашнее задание

Внутри `ledger` и `auth` код разделён на слои: `domain` (модели и проверки),
`repository` (работа с базой), `service` (логика), `grpcserver`.

## Запуск

Нужны Docker, Go и goose:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
```

```bash
cp .env.example .env
make migrate-up     # поднимает базу и применяет миграции
make compose-up     # поднимает всё остальное
curl http://localhost:8080/ping
```

Если порт 5432 занят, надо поменять `DB_HOST_PORT` и порт в `DATABASE_URL` в файле `.env`.

То же самое по шагам:

```bash
docker compose up -d db
goose -dir ledger/migrations postgres "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" up
docker compose up -d ledger
docker compose up -d gateway
docker compose ps
```

Таблицу пользователей создаёт сервис `auth-migrate`, он запускается сам.

Остановить: `make compose-down`. Удалить вместе с данными: `docker compose down -v`.
Логи: `make logs`. Запуск на сервере описан в [README_DEPLOY](gateway/README_DEPLOY.md).

### Переменные окружения

| Переменная | Что это |
|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | доступ к базе в compose |
| `DB_HOST_PORT` | порт базы на компьютере |
| `DATABASE_URL` | строка подключения для миграций и запуска без docker |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | подключение к Redis |
| `GRPC_PORT`, `AUTH_GRPC_PORT` | порты ledger и auth (50051 и 50052) |
| `LEDGER_ADDR`, `AUTH_ADDR` | адреса сервисов для gateway |
| `GATEWAY_PORT`, `HTTP_PORT` | порт gateway (8080) |
| `REQUEST_TIMEOUT` | таймаут запроса, по умолчанию 2s |
| `JWT_SECRET` | секрет для токенов, минимум 32 символа |
| `JWT_TTL` | сколько живёт токен, по умолчанию 24h |

## API

Swagger открывается по адресу http://localhost:8080/docs, сам файл лежит в
[openapi.yaml](gateway/internal/docs/openapi.yaml).

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/ping` | проверка что сервис жив |
| GET | `/ready` | проверка что ledger и auth доступны |
| POST | `/api/auth/register` | регистрация |
| POST | `/api/auth/login` | получить токен |
| POST, GET | `/api/budgets` | сохранить бюджет, список бюджетов |
| POST, GET | `/api/transactions` | добавить трату, список трат |
| POST | `/api/transactions/bulk` | добавить много трат сразу |
| GET | `/api/reports/summary?from=&to=` | отчёт за период |
| GET | `/api/transactions/export.csv` | скачать CSV |
| POST | `/api/transactions/import.csv` | загрузить CSV |

Для всех `/api`, кроме регистрации и логина, нужен токен:

```bash
curl -X POST localhost:8080/api/auth/register -d '{"email":"me@example.com","password":"secret123"}'
curl -X POST localhost:8080/api/auth/login -d '{"email":"me@example.com","password":"secret123"}'

TOKEN=сюда_вставить_access_token

curl -H "Authorization: Bearer $TOKEN" -X POST localhost:8080/api/budgets \
  -d '{"category":"еда","limit":5000}'
curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/budgets

curl -H "Authorization: Bearer $TOKEN" -X POST localhost:8080/api/transactions \
  -d '{"amount":450,"category":"еда","description":"обед","date":"2026-12-01"}'
curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/transactions

curl -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31"
```

Ошибки всегда в виде `{"error": "текст"}`:

| HTTP | gRPC | Когда |
|---|---|---|
| 400 | InvalidArgument | неправильные данные |
| 401 | Unauthenticated | нет токена, он неверный или неверный пароль |
| 409 | FailedPrecondition, AlreadyExists | превышен бюджет или email занят |
| 504 | DeadlineExceeded | не успели за `REQUEST_TIMEOUT` |
| 500 | остальные | внутренняя ошибка |

Траты и бюджеты общие для всех пользователей, токен только даёт доступ к API.

### Много трат сразу

```bash
curl -H "Authorization: Bearer $TOKEN" -X POST "localhost:8080/api/transactions/bulk?workers=4" \
  -d '[{"amount":100,"category":"транспорт","date":"2026-12-01"},{"amount":0,"category":"кафе"}]'
```

Траты обрабатывают несколько воркеров (от 1 до 32, по умолчанию 4). В ответе
сколько принято, сколько отклонено и почему. Проверка бюджета идёт под мьютексом
на категорию, поэтому параллельные запросы не могут превысить лимит. Если время
вышло, вернётся 504 и то, что успели сохранить.

### CSV

```bash
curl -H "Authorization: Bearer $TOKEN" -F "file=@examples/bank.csv" localhost:8080/api/transactions/import.csv
curl -H "Authorization: Bearer $TOKEN" "localhost:8080/api/transactions/export.csv?from=2026-12-01&to=2026-12-31"
```

В файле должны быть колонки `date`, `category`, `amount`, можно добавить
`description`. Названия можно писать по-русски: `Дата;Категория;Сумма;Описание`.
Строки с ошибками пропускаются, в ответе будет номер строки и причина.

### Отчёт

Сумма по каждой категории считается в отдельной горутине. Пока идёт расчёт, в лог
раз в 300 мс пишется сообщение. Если запрос отменён или вышло время, расчёт
останавливается. Таймаут можно проверить так:

```bash
REPORT_SIMULATED_DELAY=3s docker compose up -d --wait ledger
curl -i -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"
docker compose up -d --wait ledger
```

## Redis

Redis используется в `ledger` как кеш. Код в `ledger/internal/cache` и `ledger/internal/service`.

| Ключ | Что хранится | TTL | Когда удаляется |
|---|---|---|---|
| `report:summary:<from>:<to>` | готовый отчёт в JSON | 30 секунд | новая трата или новый бюджет |
| `budgets:all` | список бюджетов в JSON | 30 секунд | новый бюджет |

Как проверить: два раза запросить один и тот же отчёт. В первый раз в заголовке
`X-Cache` будет `MISS`, во второй `HIT`.

```bash
curl -si -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31" | grep X-Cache
curl -si -H "Authorization: Bearer $TOKEN" "localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31" | grep X-Cache
docker compose logs ledger | grep cache
docker compose exec redis redis-cli --scan
docker compose exec redis redis-cli TTL report:summary:2026-12-01:2026-12-31
```

Что получается в логах, если два раза запросить отчёт и два раза список бюджетов:

```
ledger: connected to Redis redis:6379 (db 0)
report 2026-12-01..2026-12-31: cache miss
report 2026-12-01..2026-12-31: cache hit
budgets: cache miss
budgets: cache hit
```

Настройки берутся из `REDIS_ADDR`, `REDIS_DB` и `REDIS_PASSWORD`.
Если Redis не запущен, всё работает без кеша.

## Google Таблица

Скрипт лежит в [sheets/Code.gs](sheets/Code.gs). Он добавляет в таблицу меню
«Траты»: отправить бюджеты, отправить траты, получить отчёт с диаграммой.

Как подключить:

1. Запустить проект и сделать публичный адрес: `make tunnel`. Если Cloudflare не
   работает, то `make tunnel-ssh` (Pinggy). Адрес меняется при каждом запуске.
2. Создать таблицу, открыть «Расширения», «Apps Script», вставить туда `Code.gs` и сохранить.
3. Обновить страницу таблицы, появится меню «Траты».
4. «Настроить подключение»: ввести адрес, email и пароль. Если пользователя нет, он создастся.
5. «Подготовить листы».
6. Заполнить лист «Бюджеты», нажать «Отправить бюджеты».
7. Заполнить лист «Транзакции», нажать «Отправить новые транзакции». В колонке
   «Статус» будет результат по каждой строке.
8. «Отчёт за текущий месяц».

В видео семь трат: пять сохранились, одна не прошла по бюджету, у одной дата в будущем.

## Генерация gRPC кода

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
```

Ещё нужен сам `protoc` (`brew install protobuf`). Код создаётся в папках
`ledger/ledger/v1`, `auth/auth/v1`, `gateway/ledger/v1` и `gateway/auth/v1`.

## Тесты

```bash
make test
make cover
```

Покрытие около 84% без сгенерированного кода, результат в `cover.out`. Тесты
репозиториев запускаются, только если задать `TEST_DATABASE_URL`, таблицы в этой
базе очищаются.
