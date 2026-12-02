# Все цели читают переменные из .env (если он есть) и из окружения.
-include .env
export

# protoc-gen-go, protoc-gen-go-grpc и goose ставятся через go install в GOPATH/bin
export PATH := $(shell go env GOPATH)/bin:$(PATH)

GOOSE      ?= goose
MIGRATIONS := ledger/migrations
BIN        := bin

.PHONY: help build test proto migrate-up migrate-down migrate-status \
        compose-up compose-down compose-ps logs run-ledger run-gateway clean

help:
	@echo "make build          - собрать bin/gateway и bin/ledger"
	@echo "make test           - go test ./... в обоих модулях"
	@echo "make proto          - сгенерировать gRPC-код в ledger и gateway"
	@echo "make migrate-up     - поднять db в compose и применить миграции Goose"
	@echo "make migrate-down   - откатить последнюю миграцию"
	@echo "make compose-up     - поднять стенд (db, redis, migrate, ledger, gateway)"
	@echo "make compose-down   - остановить стенд"
	@echo "make logs           - логи gateway, ledger и db"

build:
	cd ledger && CGO_ENABLED=0 go build -ldflags "-s -w" -o ../$(BIN)/ledger ./cmd/ledger
	cd gateway && CGO_ENABLED=0 go build -ldflags "-s -w" -o ../$(BIN)/gateway .

test:
	cd ledger && go test ./...
	cd gateway && go test ./...

proto:
	protoc -I ./proto \
		--go_out=./ledger --go_opt=paths=source_relative \
		--go-grpc_out=./ledger --go-grpc_opt=paths=source_relative \
		proto/ledger/v1/ledger.proto
	protoc -I ./proto \
		--go_out=./gateway --go_opt=paths=source_relative \
		--go-grpc_out=./gateway --go-grpc_opt=paths=source_relative \
		proto/ledger/v1/ledger.proto

# DATABASE_URL из .env должен смотреть на проброшенный порт базы,
# например postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable
migrate-up:
	docker compose up -d --wait db
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" down

migrate-status:
	$(GOOSE) -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" status

compose-up:
	docker compose up -d --build --wait

compose-down:
	docker compose down

compose-ps:
	docker compose ps

logs:
	docker compose logs -f gateway ledger db

# локальный запуск без docker (база и redis должны быть доступны)
run-ledger:
	cd ledger && go run ./cmd/ledger

run-gateway:
	cd gateway && go run .

clean:
	rm -rf $(BIN)
