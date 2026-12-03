# Деплой на виртуальную машину

Чек-лист для запуска стенда (db + redis + ledger + gateway) на любой VM с Docker.

Минимум: Ubuntu 22.04+ (или другой актуальный Linux), 2 vCPU, 2 ГБ RAM,
публичный IP. Go и goose на машине не нужны: всё собирается в Docker, миграции
применяет сервис `migrate` из compose.

## 1. Подключиться

```bash
ssh root@<VM_IP>
```

## 2. Поставить Docker, Compose-плагин, git и make

```bash
sudo apt update && sudo apt -y upgrade
curl -fsSL https://get.docker.com | sudo sh     # docker + docker compose plugin
sudo apt -y install git make
sudo usermod -aG docker $USER                   # чтобы запускать без sudo (перелогиниться)

docker --version
docker compose version
```

## 3. Забрать проект и заполнить .env

```bash
git clone https://github.com/shtempell12/expense-tracker.git cashapp && cd cashapp
cp .env.example .env
nano .env
```

Что поменять в `.env` на сервере:

- `POSTGRES_PASSWORD` — свой пароль, и его же подставить в `DATABASE_URL`;
- `JWT_SECRET` — свой секрет подписи токенов: `openssl rand -hex 32`
  (значение из примера на сервере использовать нельзя);
- `GATEWAY_PORT=8080` — порт, на котором gateway будет доступен снаружи;
- `LEDGER_ADDR` трогать не нужно: в compose gateway сам ходит на `ledger:50051`.
  Порт ledger наружу не публикуется.

Порт базы `DB_HOST_PORT` пробрасывается на хост, чтобы работал `make migrate-up`.
Если на сервере миграции идут через сервис `migrate`, а не с хоста, этот порт
лучше закрыть фаерволом (шаг 4) или привязать к localhost:
`DB_HOST_PORT=127.0.0.1:5432`.

## 4. Открыть порт gateway

```bash
sudo ufw allow OpenSSH
sudo ufw allow 8080/tcp
sudo ufw enable
sudo ufw status
```

Если у провайдера есть свой фаервол (security group), 8080/tcp нужно открыть
и там.

> Docker публикует порты в обход правил UFW. Поэтому всё, что не должно быть
> видно снаружи (база), не публикуем или публикуем только на `127.0.0.1`.

## 5. Миграции и запуск

```bash
docker compose up -d --wait db            # база, ждём healthy
docker compose run --rm migrate           # миграции goose (вшиты в образ ledger)
docker compose run --rm auth-migrate      # таблица users
docker compose up -d --build --wait ledger auth gateway
docker compose ps
```

Или одной командой: `make compose-up`. Она соберёт образы, применит миграции
через сервис `migrate` и дождётся, пока все сервисы станут healthy.

Логи:

```bash
docker compose logs -f gateway ledger auth   # или make logs
```

Ожидаемые строки: `ledger: gRPC server listening on 0.0.0.0:50051`, затем
`gateway: connected to ledger at ledger:50051`.

## 6. Проверка снаружи (со своего компьютера)

```bash
curl http://<VM_IP>:8080/ping
curl http://<VM_IP>:8080/ready
curl -X POST http://<VM_IP>:8080/api/auth/register -d '{"email":"me@example.com","password":"secret123"}'
curl -X POST http://<VM_IP>:8080/api/auth/login -d '{"email":"me@example.com","password":"secret123"}'
TOKEN=<access_token из ответа>
curl -H "Authorization: Bearer $TOKEN" http://<VM_IP>:8080/api/transactions
```

## Обновление

```bash
cd ~/cashapp
git pull
make compose-up      # пересоберёт образы, миграции применятся автоматически
```

## Остановка

```bash
make compose-down    # контейнеры удаляются, данные в томе pgdata остаются
# docker compose down -v — удалить вместе с данными
```

После перезагрузки VM контейнеры поднимутся сами (`restart: unless-stopped`).
