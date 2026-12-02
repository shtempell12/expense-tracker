# syntax=docker/dockerfile:1

# gateway зависит от модуля ledger через replace ../ledger,
# поэтому ledger передаётся вторым контекстом сборки:
#   docker build --build-context ledger=./ledger -t expense-gateway ./gateway
# В docker-compose.yml это сделано через additional_contexts.

FROM golang:1.26-alpine AS builder
WORKDIR /src

# сначала только go.mod/go.sum, чтобы кэшировать скачивание зависимостей
COPY --from=ledger go.mod go.sum ./ledger/
COPY go.mod go.sum ./gateway/
WORKDIR /src/gateway
RUN go mod download

COPY --from=ledger . /src/ledger/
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
