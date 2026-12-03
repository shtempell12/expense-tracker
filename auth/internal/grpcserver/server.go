// Package grpcserver — gRPC-обёртка над сервисом Auth.
package grpcserver

import (
	"context"
	"errors"
	"log"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "github.com/shtempell12/expense-tracker/auth/auth/v1"
	"github.com/shtempell12/expense-tracker/auth/internal/domain"
	"github.com/shtempell12/expense-tracker/auth/internal/service"
)

type Server struct {
	authv1.UnimplementedAuthServiceServer
	svc *service.Service
}

func New(svc *service.Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.User, error) {
	u, err := s.svc.Register(ctx, req.GetEmail(), req.GetPassword())
	if err != nil {
		return nil, toStatus("register", err)
	}
	log.Printf("auth: registered user %d", u.ID)
	return &authv1.User{Id: int64(u.ID), Email: u.Email}, nil
}

func (s *Server) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	tok, err := s.svc.Login(ctx, req.GetEmail(), req.GetPassword())
	if err != nil {
		return nil, toStatus("login", err)
	}
	return &authv1.LoginResponse{
		AccessToken: tok.AccessToken,
		TokenType:   tok.TokenType,
		ExpiresIn:   int64(tok.ExpiresIn.Seconds()),
	}, nil
}

// toStatus: неверные данные → InvalidArgument, email занят → AlreadyExists,
// неверный логин/пароль → Unauthenticated, остальное → Internal.
func toStatus(op string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request timeout")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, domain.ErrInvalidEmail), errors.Is(err, domain.ErrWeakPassword):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrUserExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, err.Error())
	}
	log.Printf("%s: %v", op, err)
	return status.Error(codes.Internal, "internal error")
}
