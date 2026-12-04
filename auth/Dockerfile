# syntax=docker/dockerfile:1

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
