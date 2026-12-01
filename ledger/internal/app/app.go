// Package app — сборка Ledger: читает конфиг из окружения, открывает
// подключения, создаёт репозитории и собирает сервис.
package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/shtempell12/expense-tracker/ledger/internal/cache"
	"github.com/shtempell12/expense-tracker/ledger/internal/db"
	"github.com/shtempell12/expense-tracker/ledger/internal/repository/memory"
	"github.com/shtempell12/expense-tracker/ledger/internal/repository/pg"
	"github.com/shtempell12/expense-tracker/ledger/internal/service"
)

type Config struct {
	DatabaseURL string
	Redis       *redis.Options

	// ReportDelay — искусственная задержка расчёта каждой категории в
	// отчёте. Только для демонстрации heartbeat и таймаутов, по умолчанию 0.
	ReportDelay time.Duration
}

// ConfigFromEnv: DATABASE_URL (или DB_*), REDIS_ADDR, REDIS_DB, REDIS_PASSWORD,
// REPORT_SIMULATED_DELAY (например "500ms").
func ConfigFromEnv() (Config, error) {
	redisOpts, err := cache.Config()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{DatabaseURL: db.DSN(), Redis: redisOpts}

	if v := os.Getenv("REPORT_SIMULATED_DELAY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("REPORT_SIMULATED_DELAY must be a duration like 500ms, got %q", v)
		}
		cfg.ReportDelay = d
	}
	return cfg, nil
}

// New подключается к PostgreSQL (обязательно) и Redis (если доступен)
// и возвращает готовый сервис и функцию закрытия ресурсов.
// Миграции здесь не запускаются — это отдельный шаг (goose up).
func New(ctx context.Context, cfg Config) (service.Service, func(), error) {
	conn, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to postgres: %w", err)
	}
	log.Println("ledger: connected to PostgreSQL")

	closers := []func() error{conn.Close}
	closeAll := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			if err := closers[i](); err != nil {
				log.Printf("ledger close: %v", err)
			}
		}
	}

	var c service.Cache
	if cfg.Redis != nil {
		rdb, err := cache.New(ctx, cfg.Redis)
		if err != nil {
			log.Printf("ledger: redis unavailable, cache disabled: %v", err)
		} else {
			log.Printf("ledger: connected to Redis %s (db %d)", cfg.Redis.Addr, cfg.Redis.DB)
			c = rdb
			closers = append(closers, rdb.Close)
		}
	}

	var opts []service.Option
	if cfg.ReportDelay > 0 {
		log.Printf("ledger: REPORT_SIMULATED_DELAY=%s (demo mode)", cfg.ReportDelay)
		opts = append(opts, service.WithCategoryDelay(cfg.ReportDelay))
	}

	svc := service.New(pg.NewBudgetRepo(conn), pg.NewExpenseRepo(conn), c, opts...)
	return svc, closeAll, nil
}

// NewInMemory — сервис на репозиториях в памяти, без базы и кеша.
// Удобно для тестов внешних слоёв.
func NewInMemory() service.Service {
	return service.New(memory.NewBudgetRepo(), memory.NewExpenseRepo(), nil)
}
