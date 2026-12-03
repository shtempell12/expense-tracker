// Ledger — gRPC-сервер бизнес-логики.
//
//	ledger                 запустить сервер (порт GRPC_PORT, по умолчанию 50051)
//	ledger migrate up      применить миграции (также down, status)
//	ledger healthcheck     проверить, что сервер отвечает (для docker healthcheck)
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"github.com/shtempell12/expense-tracker/ledger/internal/app"
	"github.com/shtempell12/expense-tracker/ledger/internal/db"
	"github.com/shtempell12/expense-tracker/ledger/internal/grpcserver"
	"github.com/shtempell12/expense-tracker/ledger/internal/service"
	ledgerv1 "github.com/shtempell12/expense-tracker/ledger/ledger/v1"
	"github.com/shtempell12/expense-tracker/ledger/migrations"
)

const (
	shutdownTimeout = 10 * time.Second
	maxMsgSize      = 16 << 20
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "", "serve":
		err = serve()
	case "migrate":
		err = migrate(os.Args[2:])
	case "healthcheck":
		err = healthcheck()
	default:
		err = fmt.Errorf("unknown command %q, use: serve | migrate up|down|status | healthcheck", cmd)
	}
	if err != nil {
		log.Fatalf("ledger: %v", err)
	}
}

func grpcPort() string {
	if p := os.Getenv("GRPC_PORT"); p != "" {
		return p
	}
	return "50051"
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := app.ConfigFromEnv()
	if err != nil {
		return err
	}
	svc, closeFn, err := app.New(ctx, cfg)
	if err != nil {
		return fmt.Errorf("%w (check that PostgreSQL is running and DATABASE_URL is set)", err)
	}
	defer closeFn()

	if path := os.Getenv("BUDGETS_FILE"); path != "" {
		if err := loadBudgets(ctx, svc, path); err != nil {
			return err
		}
	}

	addr := "0.0.0.0:" + grpcPort()
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	srv := grpc.NewServer(
		grpc.UnaryInterceptor(logUnary),
		grpc.MaxRecvMsgSize(maxMsgSize), // CSV-файлы больше стандартных 4 МБ
	)
	ledgerv1.RegisterLedgerServiceServer(srv, grpcserver.New(svc))
	hs := health.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	reflection.Register(srv) // чтобы можно было смотреть сервис через grpcurl

	errCh := make(chan error, 1)
	go func() {
		log.Printf("ledger: gRPC server listening on %s", addr)
		errCh <- srv.Serve(lis)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	// корректное завершение: перестаём быть ready, доделываем текущие
	// вызовы, новые не принимаем
	log.Println("ledger: shutting down")
	hs.Shutdown()
	done := make(chan struct{})
	go func() {
		srv.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
		log.Println("ledger: stopped")
	case <-time.After(shutdownTimeout):
		log.Println("ledger: graceful stop timed out, forcing")
		srv.Stop()
	}
	return nil
}

// logUnary пишет в лог каждый gRPC-вызов: метод, код ответа, время.
func logUnary(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	if info.FullMethod != healthpb.Health_Check_FullMethodName {
		log.Printf("grpc %s %s %s", info.FullMethod, status.Code(err), time.Since(start).Round(time.Microsecond))
	}
	return resp, err
}

func loadBudgets(ctx context.Context, svc service.Service, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open budgets file: %w", err)
	}
	defer f.Close()
	if err := service.LoadBudgets(ctx, svc, f); err != nil {
		return fmt.Errorf("load budgets from %s: %w", path, err)
	}
	log.Printf("ledger: budgets loaded from %s", path)
	return nil
}

func migrate(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ledger migrate up|down|status")
	}
	conn, err := sql.Open("pgx", db.DSN())
	if err != nil {
		return err
	}
	defer conn.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	ctx := context.Background()
	switch args[0] {
	case "up":
		return goose.UpContext(ctx, conn, ".")
	case "down":
		return goose.DownContext(ctx, conn, ".")
	case "status":
		return goose.StatusContext(ctx, conn, ".")
	default:
		return fmt.Errorf("unknown migrate command %q", args[0])
	}
}

func healthcheck() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, err := grpc.NewClient("localhost:"+grpcPort(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		return err
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("status %s", resp.GetStatus())
	}
	return nil
}
