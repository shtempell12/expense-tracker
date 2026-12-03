package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/shtempell12/expense-tracker/gateway/internal/auth"
	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const testSecret = "test-secret-0123456789-0123456789-abc"

func testVerifier(t *testing.T) *auth.Verifier {
	t.Helper()
	v, err := auth.NewVerifier(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// testToken — токен, как его выдал бы сервис Auth.
func testToken(t *testing.T) string {
	t.Helper()
	return signToken(t, testSecret, time.Now().Add(time.Hour))
}

func signToken(t *testing.T, secret string, exp time.Time) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "email": "user@example.com", "iss": auth.Issuer, "exp": exp.Unix(),
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// testRouter — роутер с проверкой токенов тестовым секретом.
func testRouter(t *testing.T, client ledgerv1.LedgerServiceClient, ready ReadyFunc, timeout time.Duration) http.Handler {
	t.Helper()
	return NewRouter(Config{Ledger: client, Tokens: testVerifier(t), Ready: ready, Timeout: timeout})
}

func authorize(t *testing.T, r *http.Request) {
	t.Helper()
	r.Header.Set("Authorization", "Bearer "+testToken(t))
}
