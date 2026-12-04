# Запуск на сервере

Нужен сервер с Ubuntu 22.04 или новее, 2 ГБ памяти и публичный IP.

```bash
ssh root@<VM_IP>
apt update
apt -y install git make
curl -fsSL https://get.docker.com | sh
```

Скачать проект и настроить:

```bash
git clone https://github.com/shtempell12/expense-tracker.git
cd expense-tracker
cp .env.example .env
nano .env
```

В `.env` надо поменять:

- `POSTGRES_PASSWORD` на свой пароль
- `JWT_SECRET` на свой секрет, можно сделать командой `openssl rand -hex 32`
- `DB_HOST_PORT=127.0.0.1:5432`, чтобы база не была видна снаружи

Открыть порт, если включён ufw:

```bash
ufw allow 8080/tcp
```

Запустить (миграции применятся сами):

```bash
make compose-up
docker compose ps
```

Проверить со своего компьютера:

```bash
curl http://<VM_IP>:8080/ping
curl http://<VM_IP>:8080/ready
```

Обновить: `git pull`, потом `make compose-up`. Остановить: `make compose-down`.
