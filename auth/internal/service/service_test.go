package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/shtempell12/expense-tracker/auth/internal/domain"
	"github.com/shtempell12/expense-tracker/auth/internal/repository/memory"
)

const testSecret = "test-secret-0123456789-0123456789-abc"

func newTestService(t *testing.T, opts ...Option) *Service {
	t.Helper()
	s, err := New(memory.NewUserRepo(), testSecret, time.Hour, append([]Option{WithBcryptCost(bcrypt.MinCost)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewRejectsShortSecret(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "short"} {
		if _, err := New(memory.NewUserRepo(), s, time.Hour); err == nil {
			t.Errorf("secret %q accepted", s)
		}
	}
}

func TestRegisterAndLogin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s := newTestService(t, WithClock(func() time.Time { return now }))

	u, err := s.Register(ctx, " User@Example.com ", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 1 || u.Email != "user@example.com" || u.PasswordHash == "secret123" {
		t.Errorf("user = %+v", u)
	}

	if _, err := s.Register(ctx, "user@example.com", "other-password"); !errors.Is(err, domain.ErrUserExists) {
		t.Errorf("duplicate: err = %v", err)
	}
	if _, err := s.Register(ctx, "bad", "secret123"); !errors.Is(err, domain.ErrInvalidEmail) {
		t.Errorf("bad email: err = %v", err)
	}

	tok, err := s.Login(ctx, "USER@example.com", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if tok.TokenType != "Bearer" || tok.ExpiresIn != time.Hour {
		t.Errorf("token = %+v", tok)
	}

	// токен подписан HS256 нашим секретом, внутри sub, email, iss, exp
	var claims Claims
	_, err = jwt.ParseWithClaims(tok.AccessToken, &claims, func(*jwt.Token) (any, error) { return []byte(testSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if claims.Subject != "1" || claims.Email != "user@example.com" || claims.Issuer != Issuer ||
		!claims.ExpiresAt.Time.Equal(now.Add(time.Hour)) {
		t.Errorf("claims = %+v", claims)
	}

	// чужим секретом не проверяется
	if _, err := jwt.Parse(tok.AccessToken, func(*jwt.Token) (any, error) { return []byte("wrong-secret-wrong-secret-wrong-secret"), nil }); err == nil {
		t.Error("token verified with wrong secret")
	}
}

func TestLoginFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestService(t)
	if _, err := s.Register(ctx, "user@example.com", "secret123"); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, email, password string }{
		{"wrong password", "user@example.com", "wrong-password"},
		{"unknown user", "nobody@example.com", "secret123"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := s.Login(ctx, tt.email, tt.password); !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Errorf("err = %v, want ErrInvalidCredentials", err)
			}
		})
	}
}

type failingRepo struct{ domain.UserRepository }

func (failingRepo) GetByEmail(context.Context, string) (domain.User, bool, error) {
	return domain.User{}, false, errors.New("db down")
}

func TestLoginRepoError(t *testing.T) {
	t.Parallel()
	s, _ := New(failingRepo{}, testSecret, time.Hour, WithBcryptCost(bcrypt.MinCost))
	if _, err := s.Login(context.Background(), "a@b.cd", "secret123"); err == nil || errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("err = %v, want internal error", err)
	}
}
