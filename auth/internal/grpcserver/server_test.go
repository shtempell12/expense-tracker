package grpcserver

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	authv1 "github.com/shtempell12/expense-tracker/auth/auth/v1"
	"github.com/shtempell12/expense-tracker/auth/internal/repository/memory"
	"github.com/shtempell12/expense-tracker/auth/internal/service"
)

func startServer(t *testing.T) authv1.AuthServiceClient {
	t.Helper()
	svc, err := service.New(memory.NewUserRepo(), "test-secret-0123456789-0123456789-abc", time.Hour, service.WithBcryptCost(bcrypt.MinCost))
	if err != nil {
		t.Fatal(err)
	}
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	authv1.RegisterAuthServiceServer(srv, New(svc))
	go func() { _ = srv.Serve(lis) }()
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); srv.Stop() })
	return authv1.NewAuthServiceClient(conn)
}

func TestAuthServer(t *testing.T) {
	t.Parallel()
	c := startServer(t)
	ctx := context.Background()

	u, err := c.Register(ctx, &authv1.RegisterRequest{Email: "user@example.com", Password: "secret123"})
	if err != nil || u.GetId() != 1 || u.GetEmail() != "user@example.com" {
		t.Fatalf("Register = %v, %v", u, err)
	}
	tok, err := c.Login(ctx, &authv1.LoginRequest{Email: "user@example.com", Password: "secret123"})
	if err != nil || tok.GetAccessToken() == "" || tok.GetTokenType() != "Bearer" || tok.GetExpiresIn() != 3600 {
		t.Fatalf("Login = %v, %v", tok, err)
	}

	tests := []struct {
		name string
		call func() error
		want codes.Code
	}{
		{"duplicate", func() error {
			_, err := c.Register(ctx, &authv1.RegisterRequest{Email: "user@example.com", Password: "secret123"})
			return err
		}, codes.AlreadyExists},
		{"bad email", func() error {
			_, err := c.Register(ctx, &authv1.RegisterRequest{Email: "nope", Password: "secret123"})
			return err
		}, codes.InvalidArgument},
		{"weak password", func() error {
			_, err := c.Register(ctx, &authv1.RegisterRequest{Email: "x@example.com", Password: "123"})
			return err
		}, codes.InvalidArgument},
		{"wrong password", func() error {
			_, err := c.Login(ctx, &authv1.LoginRequest{Email: "user@example.com", Password: "wrong-pass"})
			return err
		}, codes.Unauthenticated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := status.Code(tt.call()); got != tt.want {
				t.Errorf("code = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestToStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want codes.Code
	}{
		{context.DeadlineExceeded, codes.DeadlineExceeded},
		{context.Canceled, codes.Canceled},
		{errors.New("db down"), codes.Internal},
	}
	for _, tt := range tests {
		if got := status.Code(toStatus("test", tt.err)); got != tt.want {
			t.Errorf("toStatus(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
}
