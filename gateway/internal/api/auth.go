package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	authv1 "github.com/shtempell12/expense-tracker/gateway/auth/v1"
	"github.com/shtempell12/expense-tracker/gateway/internal/auth"
)

type ctxKey int

const claimsKey ctxKey = 1

// ClaimsFrom — данные пользователя из проверенного токена.
func ClaimsFrom(ctx context.Context) (auth.Claims, bool) {
	c, ok := ctx.Value(claimsKey).(auth.Claims)
	return c, ok
}

// RequireAuth пропускает запрос только с валидным заголовком
// Authorization: Bearer <JWT>, иначе 401.
func RequireAuth(v TokenVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearerToken(r.Header.Get("Authorization"))
			if !ok {
				unauthorized(w, "missing bearer token: use header Authorization: Bearer <token> from POST /api/auth/login")
				return
			}
			if v == nil {
				unauthorized(w, "invalid token")
				return
			}
			claims, err := v.Verify(token)
			if err != nil {
				msg := "invalid token"
				if errors.Is(err, auth.ErrTokenExpired) {
					msg = "token expired"
				}
				unauthorized(w, msg)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey, claims)))
		})
	}
}

func bearerToken(header string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func unauthorized(w http.ResponseWriter, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="expense-tracker"`)
	writeError(w, http.StatusUnauthorized, msg)
}

type AuthHandlers struct {
	auth authv1.AuthServiceClient
}

type CredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type UserResponse struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

// Register — POST /api/auth/register {"email","password"} → 201.
func (h *AuthHandlers) Register(w http.ResponseWriter, r *http.Request) {
	var req CredentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := h.auth.Register(r.Context(), &authv1.RegisterRequest{Email: req.Email, Password: req.Password})
	if err != nil {
		writeGRPCError(w, r, "register", err)
		return
	}
	writeJSON(w, http.StatusCreated, UserResponse{ID: u.GetId(), Email: u.GetEmail()})
}

// Login — POST /api/auth/login {"email","password"} → 200 с токеном.
func (h *AuthHandlers) Login(w http.ResponseWriter, r *http.Request) {
	var req CredentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tok, err := h.auth.Login(r.Context(), &authv1.LoginRequest{Email: req.Email, Password: req.Password})
	if err != nil {
		writeGRPCError(w, r, "login", err)
		return
	}
	writeJSON(w, http.StatusOK, TokenResponse{
		AccessToken: tok.GetAccessToken(),
		TokenType:   tok.GetTokenType(),
		ExpiresIn:   tok.GetExpiresIn(),
	})
}
