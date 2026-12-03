# syntax=docker/dockerfile:1

# docker build -t expense-auth ./auth
#   /app/auth                 gRPC-сервер на :50052 (GRPC_PORT), нужны DATABASE_URL и JWT_SECRET
#   /app/auth migrate up      миграции Goose (вшиты в бинарь)
#   /app/auth healthcheck     проверка для docker healthcheck

FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-s -w" -o /out/auth ./cmd/auth

FROM alpine:3.22 AS runner
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H app
WORKDIR /app
COPY --from=builder /out/auth /app/auth
USER app
ENV GRPC_PORT=50052
EXPOSE 50052
CMD ["/app/auth"]
