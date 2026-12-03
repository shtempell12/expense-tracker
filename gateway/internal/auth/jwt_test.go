package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const secret = "test-secret-0123456789-0123456789-abc"

func sign(t *testing.T, method jwt.SigningMethod, key any, c jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, c).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerify(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	v, err := NewVerifier(secret)
	if err != nil {
		t.Fatal(err)
	}
	v.now = func() time.Time { return now }

	good := jwt.MapClaims{"sub": "7", "email": "a@b.cd", "iss": Issuer, "exp": now.Add(time.Hour).Unix()}
	with := func(k string, val any) jwt.MapClaims {
		c := jwt.MapClaims{}
		for kk, vv := range good {
			c[kk] = vv
		}
		if val == nil {
			delete(c, k)
		} else {
			c[k] = val
		}
		return c
	}

	tests := []struct {
		name  string
		token string
		want  error
	}{
		{"ok", sign(t, jwt.SigningMethodHS256, []byte(secret), good), nil},
		{"expired", sign(t, jwt.SigningMethodHS256, []byte(secret), with("exp", now.Add(-time.Hour).Unix())), ErrTokenExpired},
		{"within leeway", sign(t, jwt.SigningMethodHS256, []byte(secret), with("exp", now.Add(-10*time.Second).Unix())), nil},
		{"no exp", sign(t, jwt.SigningMethodHS256, []byte(secret), with("exp", nil)), ErrInvalidToken},
		{"wrong secret", sign(t, jwt.SigningMethodHS256, []byte("another-secret-another-secret-12345"), good), ErrInvalidToken},
		{"wrong issuer", sign(t, jwt.SigningMethodHS256, []byte(secret), with("iss", "someone")), ErrInvalidToken},
		{"bad sub", sign(t, jwt.SigningMethodHS256, []byte(secret), with("sub", "abc")), ErrInvalidToken},
		{"alg none", sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, good), ErrInvalidToken},
		{"HS512 not allowed", sign(t, jwt.SigningMethodHS512, []byte(secret), good), ErrInvalidToken},
		{"garbage", "not.a.token", ErrInvalidToken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := v.Verify(tt.token)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if err == nil && (c.UserID != 7 || c.Email != "a@b.cd") {
				t.Errorf("claims = %+v", c)
			}
		})
	}
}

func TestNewVerifierShortSecret(t *testing.T) {
	t.Parallel()
	if _, err := NewVerifier("short"); err == nil {
		t.Error("short secret accepted")
	}
}
