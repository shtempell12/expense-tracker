// Package ledgerclient — подключение Gateway к Ledger по gRPC.
package ledgerclient

import (
	"context"
	"fmt"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const maxMsgSize = 32 << 20

type Client struct {
	ledgerv1.LedgerServiceClient
	conn   *grpc.ClientConn
	health healthpb.HealthClient
	addr   string
}

// New создаёт клиента. Само соединение устанавливается лениво, при первом
// вызове, поэтому New не падает, если Ledger ещё не поднялся.
func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxMsgSize)), // большой CSV-экспорт
	)
	if err != nil {
		return nil, fmt.Errorf("create grpc client for %s: %w", addr, err)
	}
	return &Client{
		LedgerServiceClient: ledgerv1.NewLedgerServiceClient(conn),
		conn:                conn,
		health:              healthpb.NewHealthClient(conn),
		addr:                addr,
	}, nil
}

// Ready проверяет, что Ledger отвечает и готов (gRPC health check).
func (c *Client) Ready(ctx context.Context) error {
	resp, err := c.health.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		return fmt.Errorf("ledger %s: %w", c.addr, err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("ledger %s: %s", c.addr, resp.GetStatus())
	}
	return nil
}

// WaitReady ждёт готовности Ledger не дольше timeout и пишет результат в лог.
// Не фатально: если Ledger поднимется позже, Gateway подключится сам.
func (c *Client) WaitReady(ctx context.Context, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		checkCtx, checkCancel := context.WithTimeout(ctx, time.Second)
		err := c.Ready(checkCtx)
		checkCancel()
		if err == nil {
			log.Printf("gateway: connected to ledger at %s", c.addr)
			return
		}
		select {
		case <-ctx.Done():
			log.Printf("gateway: ledger at %s is not ready yet: %v", c.addr, err)
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Client) Close() error {
	return c.conn.Close()
}
