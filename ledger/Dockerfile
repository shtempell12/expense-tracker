# syntax=docker/dockerfile:1

# docker build -t expense-ledger ./ledger
#   /app/ledger                 gRPC-сервер на :50051 (GRPC_PORT)
#   /app/ledger migrate up      миграции Goose (вшиты в бинарь)
#   /app/ledger healthcheck     проверка для docker healthcheck

FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.22 AS runner
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H app
WORKDIR /app
COPY --from=builder /out/ledger /app/ledger
COPY budgets.json /app/budgets.json
USER app
ENV GRPC_PORT=50051
EXPOSE 50051
CMD ["/app/ledger"]
