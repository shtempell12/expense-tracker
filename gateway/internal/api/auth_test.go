package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "github.com/shtempell12/expense-tracker/gateway/auth/v1"
)

// fakeAuth — сервис Auth в памяти.
type fakeAuth struct {
	authv1.UnimplementedAuthServiceServer
	users map[string]string
}

func (f *fakeAuth) Register(_ context.Context, req *authv1.RegisterRequest) (*authv1.User, error) {
	if !strings.Contains(req.GetEmail(), "@") {
		return nil, status.Error(codes.InvalidArgument, "invalid email")
	}
	if _, ok := f.users[req.GetEmail()]; ok {
		return nil, status.Error(codes.AlreadyExists, "user already exists")
	}
	f.users[req.GetEmail()] = req.GetPassword()
	return &authv1.User{Id: int64(len(f.users)), Email: req.GetEmail()}, nil
}

func (f *fakeAuth) Login(_ context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	if p, ok := f.users[req.GetEmail()]; !ok || p != req.GetPassword() {
		return nil, status.Error(codes.Unauthenticated, "invalid email or password")
	}
	return &authv1.LoginResponse{AccessToken: "jwt-from-auth", TokenType: "Bearer", ExpiresIn: 86400}, nil
}

func authRouter(t *testing.T) http.Handler {
	t.Helper()
	fa := &fakeAuth{users: map[string]string{}}
	conn := startConn(t, func(s *grpc.Server) { authv1.RegisterAuthServiceServer(s, fa) })
	return NewRouter(Config{
		Ledger: startFake(t, newFakeLedger()),
		Auth:   authv1.NewAuthServiceClient(conn),
		Tokens: testVerifier(t),
	})
}

func TestAuthEndpoints(t *testing.T) {
	t.Parallel()
	router := authRouter(t)
	creds := `{"email":"user@example.com","password":"secret123"}`

	// без токена — это публичные эндпоинты
	rec := doRequestAuth(t, router, http.MethodPost, "/api/auth/register", creds, "")
	checkResponse(t, rec, http.StatusCreated)
	if u := decode[UserResponse](t, rec); u.ID != 1 || u.Email != "user@example.com" {
		t.Errorf("user = %+v", u)
	}

	rec = doRequestAuth(t, router, http.MethodPost, "/api/auth/login", creds, "")
	checkResponse(t, rec, http.StatusOK)
	if tok := decode[TokenResponse](t, rec); tok.AccessToken != "jwt-from-auth" || tok.TokenType != "Bearer" || tok.ExpiresIn != 86400 {
		t.Errorf("token = %+v", tok)
	}

	bad := []struct {
		name, path, body string
		want             int
		wantErr          string
	}{
		{"duplicate", "/api/auth/register", creds, http.StatusConflict, "already exists"},
		{"invalid email", "/api/auth/register", `{"email":"nope","password":"secret123"}`, http.StatusBadRequest, "invalid email"},
		{"register bad json", "/api/auth/register", `{"email":`, http.StatusBadRequest, "invalid json"},
		{"wrong password", "/api/auth/login", `{"email":"user@example.com","password":"wrong"}`, http.StatusUnauthorized, "invalid email or password"},
		{"login unknown field", "/api/auth/login", `{"login":"x"}`, http.StatusBadRequest, "invalid json"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequestAuth(t, router, http.MethodPost, tt.path, tt.body, "")
			checkResponse(t, rec, tt.want)
			checkErrorBody(t, rec, tt.wantErr)
		})
	}

	t.Run("method not allowed", func(t *testing.T) {
		checkResponse(t, doRequestAuth(t, router, http.MethodGet, "/api/auth/login", "", ""), http.StatusMethodNotAllowed)
		checkResponse(t, doRequestAuth(t, router, http.MethodGet, "/api/auth/register", "", ""), http.StatusMethodNotAllowed)
	})
}

// Все прикладные эндпоинты без валидного токена отвечают 401.
func TestProtectedEndpoints(t *testing.T) {
	t.Parallel()
	router, svc := newTestRouter(t)
	endpoints := []struct{ method, path string }{
		{http.MethodGet, "/api/transactions"},
		{http.MethodPost, "/api/transactions"},
		{http.MethodPost, "/api/transactions/bulk"},
		{http.MethodGet, "/api/transactions/export.csv"},
		{http.MethodPost, "/api/transactions/import.csv"},
		{http.MethodGet, "/api/budgets"},
		{http.MethodPost, "/api/budgets"},
		{http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30"},
		{http.MethodGet, "/api/unknown"},
	}
	headers := []struct{ name, value, wantErr string }{
		{"no header", "", "missing bearer token"},
		{"basic scheme", "Basic dXNlcjpwYXNz", "missing bearer token"},
		{"empty bearer", "Bearer ", "missing bearer token"},
		{"garbage", "Bearer abc.def.ghi", "invalid token"},
		{"wrong secret", "Bearer " + signToken(t, "another-secret-another-secret-12345", time.Now().Add(time.Hour)), "invalid token"},
		{"expired", "Bearer " + signToken(t, testSecret, time.Now().Add(-time.Hour)), "token expired"},
	}
	for _, e := range endpoints {
		for _, h := range headers {
			t.Run(e.method+" "+e.path+" "+h.name, func(t *testing.T) {
				rec := doRequestAuth(t, router, e.method, e.path, `{"amount":1,"category":"еда"}`, h.value)
				checkResponse(t, rec, http.StatusUnauthorized)
				checkErrorBody(t, rec, h.wantErr)
				if !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
					t.Errorf("WWW-Authenticate = %q", rec.Header().Get("WWW-Authenticate"))
				}
			})
		}
	}
	if svc.txCount() != 0 || svc.budgetCount() != 0 {
		t.Error("request without token reached ledger")
	}

	t.Run("lowercase bearer ok", func(t *testing.T) {
		checkResponse(t, doRequestAuth(t, router, http.MethodGet, "/api/budgets", "", "bearer "+testToken(t)), http.StatusOK)
	})
	t.Run("public without token", func(t *testing.T) {
		checkResponse(t, doRequestAuth(t, router, http.MethodGet, "/ping", "", ""), http.StatusOK)
		checkResponse(t, doRequestAuth(t, router, http.MethodGet, "/ready", "", ""), http.StatusOK)
	})
}

func TestRequireAuth(t *testing.T) {
	t.Parallel()
	var gotEmail string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := ClaimsFrom(r.Context())
		gotEmail = c.Email
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	authorize(t, req)
	rec := httptest.NewRecorder()
	RequireAuth(testVerifier(t))(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || gotEmail != "user@example.com" {
		t.Errorf("status = %d, email = %q", rec.Code, gotEmail)
	}

	// без верификатора — закрыто для всех
	rec = httptest.NewRecorder()
	RequireAuth(nil)(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("nil verifier: status = %d, want 401", rec.Code)
	}
}
