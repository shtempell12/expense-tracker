// Package service — регистрация, логин и выпуск JWT.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/shtempell12/expense-tracker/auth/internal/domain"
)

const (
	Issuer        = "expense-tracker-auth"
	MinSecretLen  = 32
	DefaultTTL    = 24 * time.Hour
	TokenTypeAuth = "Bearer"
)

// Claims — содержимое токена: sub = id пользователя, email — для логов.
type Claims struct {
	Email string `json:"email"`
	jwt.RegisteredClaims
}

type Token struct {
	AccessToken string
	TokenType   string
	ExpiresIn   time.Duration
}

type Service struct {
	users  domain.UserRepository
	secret []byte
	ttl    time.Duration
	cost   int
	now    func() time.Time

	dummyHash []byte // чтобы логин несуществующего пользователя шёл так же долго
}

type Option func(*Service)

// WithBcryptCost — для тестов (bcrypt.MinCost), по умолчанию bcrypt.DefaultCost.
func WithBcryptCost(cost int) Option { return func(s *Service) { s.cost = cost } }

func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

func New(users domain.UserRepository, secret string, ttl time.Duration, opts ...Option) (*Service, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("JWT secret must be at least %d characters", MinSecretLen)
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	s := &Service{users: users, secret: []byte(secret), ttl: ttl, cost: bcrypt.DefaultCost, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	h, err := bcrypt.GenerateFromPassword([]byte("dummy-password"), s.cost)
	if err != nil {
		return nil, err
	}
	s.dummyHash = h
	return s, nil
}

func (s *Service) Register(ctx context.Context, email, password string) (domain.User, error) {
	email = domain.NormalizeEmail(email)
	if err := domain.ValidateCredentials(email, password); err != nil {
		return domain.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}
	u := domain.User{Email: email, PasswordHash: string(hash)}
	id, err := s.users.Create(ctx, u)
	if err != nil {
		return domain.User{}, err
	}
	u.ID = id
	return u, nil
}

// Login проверяет пароль и выдаёт токен. Неверный email и неверный пароль
// неразличимы снаружи: одна ошибка и примерно одно время ответа.
func (s *Service) Login(ctx context.Context, email, password string) (Token, error) {
	u, ok, err := s.users.GetByEmail(ctx, domain.NormalizeEmail(email))
	if err != nil {
		return Token{}, err
	}
	hash := s.dummyHash
	if ok {
		hash = []byte(u.PasswordHash)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || !ok {
		if err != nil && !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return Token{}, fmt.Errorf("compare password: %w", err)
		}
		return Token{}, domain.ErrInvalidCredentials
	}

	now := s.now()
	claims := Claims{
		Email: u.Email,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    Issuer,
			Subject:   strconv.Itoa(u.ID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return Token{}, fmt.Errorf("sign token: %w", err)
	}
	return Token{AccessToken: signed, TokenType: TokenTypeAuth, ExpiresIn: s.ttl}, nil
}
