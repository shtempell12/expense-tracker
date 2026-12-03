package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateCredentials(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, email, password string
		want                  error
	}{
		{"ok", "user@example.com", "secret123", nil},
		{"cyrillic password", "user@example.com", "пароль-длинный", nil},
		{"empty email", "", "secret123", ErrInvalidEmail},
		{"no at", "user.example.com", "secret123", ErrInvalidEmail},
		{"no domain dot", "user@localhost", "secret123", ErrInvalidEmail},
		{"with name", "Вася <user@example.com>", "secret123", ErrInvalidEmail},
		{"short password", "user@example.com", "1234567", ErrWeakPassword},
		{"too long password", "user@example.com", strings.Repeat("a", 73), ErrWeakPassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := ValidateCredentials(tt.email, tt.password); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	t.Parallel()
	if got := NormalizeEmail("  User@Example.COM "); got != "user@example.com" {
		t.Errorf("got %q", got)
	}
}
