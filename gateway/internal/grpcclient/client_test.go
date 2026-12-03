package grpcclient

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestReady(t *testing.T) {
	t.Parallel()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	hs := health.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	c, err := Dial("ledger", lis.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Ready(ctx); err != nil {
		t.Fatalf("Ready = %v, want nil", err)
	}
	c.WaitReady(ctx, time.Second)

	// сервер останавливается — health отвечает NOT_SERVING
	hs.Shutdown()
	if err := c.Ready(ctx); err == nil {
		t.Error("Ready = nil after shutdown, want error")
	}
}

func TestReadyLedgerDown(t *testing.T) {
	t.Parallel()
	lis, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := lis.Addr().String()
	lis.Close() // никто не слушает

	c, err := Dial("ledger", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	c.WaitReady(context.Background(), 600*time.Millisecond)
	if time.Since(start) > 3*time.Second {
		t.Error("WaitReady did not respect timeout")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := c.Ready(ctx); err == nil {
		t.Error("Ready = nil with ledger down")
	}
}
