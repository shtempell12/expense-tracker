package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/shtempell12/expense-tracker/gateway/internal/api"
	"github.com/shtempell12/expense-tracker/gateway/internal/ledgerclient"
)

const shutdownTimeout = 10 * time.Second

var errShuttingDown = errors.New("shutting down")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ledgerAddr := getenv("LEDGER_ADDR", "localhost:50051")
	client, err := ledgerclient.New(ledgerAddr)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}
	defer client.Close()
	client.WaitReady(ctx, 10*time.Second)

	addr := ":" + getenv("HTTP_PORT", "8080")
	timeout := api.DefaultRequestTimeout
	if v := os.Getenv("REQUEST_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			log.Fatalf("REQUEST_TIMEOUT must be a positive duration like 2s or 50ms, got %q", v)
		}
		timeout = d
	}
	log.Printf("gateway: request timeout %s", timeout)

	// во время остановки /ready сразу отвечает 503
	var shuttingDown atomic.Bool
	ready := func(ctx context.Context) error {
		if shuttingDown.Load() {
			return errShuttingDown
		}
		return client.Ready(ctx)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.NewRouter(client, ready, timeout),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("gateway: listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		log.Fatalf("gateway: %v", err)
	case <-ctx.Done():
	}

	// корректное завершение: новые соединения не принимаем, текущие
	// запросы доделываем, потом закрываем gRPC-соединение (defer)
	log.Println("gateway: shutting down")
	shuttingDown.Store(true)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("gateway: shutdown: %v", err)
	}
	log.Println("gateway: stopped")
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
