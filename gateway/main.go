package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shtempell12/expense-tracker/gateway/internal/api"
	"github.com/shtempell12/expense-tracker/ledger"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Готовый сервис Ledger из фабрики. Как он хранит данные,
	// Gateway не знает.
	svc, closeFn, err := ledger.New(ctx)
	if err != nil {
		log.Fatalf("init ledger: %v", err)
	}
	defer closeFn()

	addr := ":8080"
	if port := os.Getenv("HTTP_PORT"); port != "" {
		addr = ":" + port
	}
	timeout := api.DefaultRequestTimeout
	if v := os.Getenv("REQUEST_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			log.Fatalf("REQUEST_TIMEOUT must be a positive duration like 2s or 50ms, got %q", v)
		}
		timeout = d
	}
	log.Printf("request timeout: %s", timeout)

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.NewRouter(svc, timeout),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("Gateway listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
