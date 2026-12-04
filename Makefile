-include .env
export

# чтобы находились goose и плагины protoc
export PATH := $(shell go env GOPATH)/bin:$(PATH)

GOOSE      ?= goose
MIGRATIONS := ledger/migrations
AUTH_MIGRATIONS := auth/migrations
AUTH_TABLE := auth_goose_db_version
BIN        := bin

.PHONY: help build test cover proto migrate-up migrate-down migrate-down-auth migrate-status \
        compose-up compose-down compose-ps tunnel tunnel-ssh tunnel-url tunnel-down logs run-ledger run-auth run-gateway clean

help:
	@echo "make build          - собрать все сервисы"
	@echo "make test           - go test ./... во всех модулях"
	@echo "make cover          - cover.out и cover.html по всем сервисам"
	@echo "make proto          - сгенерировать код из proto"
	@echo "make migrate-up     - поднять db в compose и применить миграции Goose"
	@echo "make migrate-down   - откатить последнюю миграцию"
	@echo "make compose-up     - поднять стенд (db, redis, migrate, ledger, auth, gateway)"
	@echo "make compose-down   - остановить стенд"
	@echo "make logs           - логи gateway, ledger, auth и db"
	@echo "make tunnel         - публичный адрес API для Google Таблиц (cloudflared)"
	@echo "make tunnel-ssh     - то же через Pinggy по SSH (если cloudflared заблокирован)"

build:
	cd ledger && CGO_ENABLED=0 go build -ldflags "-s -w" -o ../$(BIN)/ledger ./cmd/ledger
	cd auth && CGO_ENABLED=0 go build -ldflags "-s -w" -o ../$(BIN)/auth ./cmd/auth
	cd gateway && CGO_ENABLED=0 go build -ldflags "-s -w" -o ../$(BIN)/gateway .

test:
	cd ledger && go test ./...
	cd auth && go test ./...
	cd gateway && go test ./...

# покрытие без сгенерированного кода и main
cover:
	go test -race -coverprofile=cover.raw ./ledger/... ./auth/... ./gateway/...
	grep -vE '/(ledger|auth)/v1/|/cmd/|expense-tracker/gateway/main.go' cover.raw > cover.out
	rm -f cover.raw
	go tool cover -func=cover.out | tail -1
	go tool cover -html=cover.out -o cover.html

proto:
	protoc -I ./proto \
		--go_out=./ledger --go_opt=paths=source_relative \
		--go-grpc_out=./ledger --go-grpc_opt=paths=source_relative \
		proto/ledger/v1/ledger.proto
	protoc -I ./proto \
		--go_out=./auth --go_opt=paths=source_relative \
		--go-grpc_out=./auth --go-grpc_opt=paths=source_relative \
		proto/auth/v1/auth.proto
	protoc -I ./proto \
		--go_out=./gateway --go_opt=paths=source_relative \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
		proto/ledger/v1/ledger.proto proto/auth/v1/auth.proto

migrate-up:
	docker compose up -d --wait db
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" up
	$(GOOSE) -dir $(AUTH_MIGRATIONS) -table $(AUTH_TABLE) postgres "$(DATABASE_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" down

migrate-down-auth:
	$(GOOSE) -dir $(AUTH_MIGRATIONS) -table $(AUTH_TABLE) postgres "$(DATABASE_URL)" down

migrate-status:
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" status
	$(GOOSE) -dir $(AUTH_MIGRATIONS) -table $(AUTH_TABLE) postgres "$(DATABASE_URL)" status

compose-up:
	docker compose up -d --build --wait

compose-down:
	docker compose --profile public down

# публичный адрес для google таблицы
tunnel:
	docker compose --profile public up -d tunnel
	@echo "ждём адрес туннеля..."
	@for i in $$(seq 1 30); do \
		url=$$(docker compose logs tunnel 2>/dev/null | grep -o 'https://[a-z0-9-]*\.trycloudflare\.com' | tail -1); \
		if [ -n "$$url" ]; then echo "публичный адрес API: $$url"; exit 0; fi; sleep 1; \
	done; echo "адрес не появился, смотрите: docker compose logs tunnel"; exit 1

# если cloudflare не работает
tunnel-ssh:
	ssh -p 443 -o StrictHostKeyChecking=accept-new -o ServerAliveInterval=30 -R0:localhost:$${GATEWAY_PORT:-8080} a.pinggy.io

tunnel-url:
	@docker compose logs tunnel 2>/dev/null | grep -o 'https://[a-z0-9-]*\.trycloudflare\.com' | tail -1

tunnel-down:
	docker compose --profile public stop tunnel

compose-ps:
	docker compose ps

logs:
	docker compose logs -f gateway ledger auth db

# запуск без docker
run-ledger:
	cd ledger && go run ./cmd/ledger

run-auth:
	cd auth && go run ./cmd/auth

run-gateway:
	cd gateway && go run .

clean:
	rm -rf $(BIN)
