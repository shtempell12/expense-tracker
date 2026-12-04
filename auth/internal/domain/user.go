// Package domain - пользователь
package domain

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

var (
	ErrInvalidEmail       = errors.New("invalid email")
	ErrWeakPassword       = errors.New("password must be from 8 to 72 characters")
	ErrUserExists         = errors.New("user already exists")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

type User struct {
	ID           int
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidateCredentials(email, password string) error {
	if email == "" || len(email) > 254 {
		return fmt.Errorf("%w: %q", ErrInvalidEmail, email)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return fmt.Errorf("%w: %q", ErrInvalidEmail, email)
	}
	// bcrypt учитывает только первые 72 байта
	if len([]rune(password)) < 8 || len(password) > 72 {
		return ErrWeakPassword
	}
	return nil
}

type UserRepository interface {
	// ErrUserExists если email занят
	Create(ctx context.Context, u User) (int, error)
	// false если не найден
	GetByEmail(ctx context.Context, email string) (User, bool, error)
}
