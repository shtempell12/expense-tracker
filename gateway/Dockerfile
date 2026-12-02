# syntax=docker/dockerfile:1

# docker build -t expense-gateway ./gateway
# Gateway ходит в Ledger по gRPC и от модуля ledger не зависит:
# сгенерированный код лежит в gateway/ledger/v1.

FROM golang:1.26-alpine AS builder
WORKDIR /src

# сначала только go.mod/go.sum, чтобы кэшировать скачивание зависимостей
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-s -w" -o /out/gateway .

FROM alpine:3.22 AS runner
RUN apk add --no-cache ca-certificates tzdata wget \
    && adduser -D -H app
WORKDIR /app
COPY --from=builder /out/gateway /app/gateway
USER app
ENV HTTP_PORT=8080
EXPOSE 8080
CMD ["/app/gateway"]
