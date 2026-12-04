// Package memory хранит пользователей в памяти, для тестов
package memory

import (
	"context"
	"sync"
	"time"

	"github.com/shtempell12/expense-tracker/auth/internal/domain"
)

type UserRepo struct {
	mu    sync.Mutex
	users map[string]domain.User
}

func NewUserRepo() *UserRepo {
	return &UserRepo{users: map[string]domain.User{}}
}

func (r *UserRepo) Create(_ context.Context, u domain.User) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[u.Email]; ok {
		return 0, domain.ErrUserExists
	}
	u.ID = len(r.users) + 1
	u.CreatedAt = time.Now()
	r.users[u.Email] = u
	return u.ID, nil
}

func (r *UserRepo) GetByEmail(_ context.Context, email string) (domain.User, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[email]
	return u, ok, nil
}
