// Package grpcclient — подключение Gateway к внутренним gRPC-сервисам
// (Ledger, Auth) и проверка их готовности через gRPC health check.
package grpcclient

import (
	"context"
	"fmt"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

const maxMsgSize = 32 << 20 // большой CSV-экспорт

type Conn struct {
	*grpc.ClientConn
	health healthpb.HealthClient
	name   string
	addr   string
}

// Dial создаёт соединение. Само подключение ленивое, при первом вызове,
// поэтому Dial не падает, если сервис ещё не поднялся.
func Dial(name, addr string) (*Conn, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxMsgSize)),
	)
	if err != nil {
		return nil, fmt.Errorf("create grpc client for %s %s: %w", name, addr, err)
	}
	return &Conn{ClientConn: conn, health: healthpb.NewHealthClient(conn), name: name, addr: addr}, nil
}

// Ready проверяет, что сервис отвечает и готов.
func (c *Conn) Ready(ctx context.Context) error {
	resp, err := c.health.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.name, c.addr, err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("%s %s: %s", c.name, c.addr, resp.GetStatus())
	}
	return nil
}

// WaitReady ждёт готовности не дольше timeout и пишет результат в лог.
// Не фатально: если сервис поднимется позже, gRPC переподключится сам.
func (c *Conn) WaitReady(ctx context.Context, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		checkCtx, checkCancel := context.WithTimeout(ctx, time.Second)
		err := c.Ready(checkCtx)
		checkCancel()
		if err == nil {
			log.Printf("gateway: connected to %s at %s", c.name, c.addr)
			return
		}
		select {
		case <-ctx.Done():
			log.Printf("gateway: %s at %s is not ready yet: %v", c.name, c.addr, err)
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
