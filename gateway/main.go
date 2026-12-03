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

	authv1 "github.com/shtempell12/expense-tracker/gateway/auth/v1"
	"github.com/shtempell12/expense-tracker/gateway/internal/api"
	"github.com/shtempell12/expense-tracker/gateway/internal/auth"
	"github.com/shtempell12/expense-tracker/gateway/internal/grpcclient"
	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const shutdownTimeout = 10 * time.Second

var errShuttingDown = errors.New("shutting down")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// секрет обязателен: без него gateway не запустится
	verifier, err := auth.NewVerifier(os.Getenv("JWT_SECRET"))
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}

	ledgerConn, err := grpcclient.Dial("ledger", getenv("LEDGER_ADDR", "localhost:50051"))
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}
	defer ledgerConn.Close()
	authConn, err := grpcclient.Dial("auth", getenv("AUTH_ADDR", "localhost:50052"))
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}
	defer authConn.Close()
	ledgerConn.WaitReady(ctx, 10*time.Second)
	authConn.WaitReady(ctx, 10*time.Second)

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
		if err := ledgerConn.Ready(ctx); err != nil {
			return err
		}
		return authConn.Ready(ctx)
	}

	srv := &http.Server{
		Addr: addr,
		Handler: api.NewRouter(api.Config{
			Ledger:  ledgerv1.NewLedgerServiceClient(ledgerConn),
			Auth:    authv1.NewAuthServiceClient(authConn),
			Tokens:  verifier,
			Ready:   ready,
			Timeout: timeout,
		}),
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
