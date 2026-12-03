// Auth — gRPC-сервис регистрации и логина, выдаёт JWT.
//
//	auth                 запустить сервер (GRPC_PORT, по умолчанию 50052)
//	auth migrate up      миграции (также down, status)
//	auth healthcheck     проверка для docker healthcheck
//
// Переменные: DATABASE_URL, JWT_SECRET (не короче 32 символов), JWT_TTL (24h).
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

	authv1 "github.com/shtempell12/expense-tracker/auth/auth/v1"
	"github.com/shtempell12/expense-tracker/auth/internal/grpcserver"
	"github.com/shtempell12/expense-tracker/auth/internal/repository/pg"
	"github.com/shtempell12/expense-tracker/auth/internal/service"
	"github.com/shtempell12/expense-tracker/auth/migrations"
)

const shutdownTimeout = 10 * time.Second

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
		log.Fatalf("auth: %v", err)
	}
}

func grpcPort() string {
	if p := os.Getenv("GRPC_PORT"); p != "" {
		return p
	}
	return "50052"
}

func openDB(ctx context.Context) (*sql.DB, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(5)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	return conn, nil
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ttl := service.DefaultTTL
	if v := os.Getenv("JWT_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return fmt.Errorf("JWT_TTL must be a duration like 24h, got %q", v)
		}
		ttl = d
	}

	conn, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	log.Println("auth: connected to PostgreSQL")

	svc, err := service.New(pg.NewUserRepo(conn), os.Getenv("JWT_SECRET"), ttl)
	if err != nil {
		return err // секрет не задан или слишком короткий — не стартуем
	}

	addr := "0.0.0.0:" + grpcPort()
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	srv := grpc.NewServer(grpc.UnaryInterceptor(logUnary))
	authv1.RegisterAuthServiceServer(srv, grpcserver.New(svc))
	hs := health.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	reflection.Register(srv)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("auth: gRPC server listening on %s (token ttl %s)", addr, ttl)
		errCh <- srv.Serve(lis)
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Println("auth: shutting down")
	hs.Shutdown()
	done := make(chan struct{})
	go func() {
		srv.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownTimeout):
		srv.Stop()
	}
	log.Println("auth: stopped")
	return nil
}

func logUnary(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	if info.FullMethod != healthpb.Health_Check_FullMethodName {
		log.Printf("grpc %s %s %s", info.FullMethod, status.Code(err), time.Since(start).Round(time.Microsecond))
	}
	return resp, err
}

func migrate(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: auth migrate up|down|status")
	}
	conn, err := openDB(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()

	goose.SetBaseFS(migrations.FS)
	goose.SetTableName(migrations.TableName)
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
