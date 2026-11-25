package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"log"

	rediscache "github.com/shtempell12/expense-tracker/ledger/internal/cache"
	"github.com/shtempell12/expense-tracker/ledger/internal/db"
)

var closers []func() error

// Init подключает Ledger к PostgreSQL и Redis по переменным окружения.
// Без базы работать нельзя — возвращаем ошибку. Без Redis работаем,
// просто без кеша.
func Init(ctx context.Context) error {
	conn, err := db.Open(ctx, db.DSN())
	if err != nil {
		return fmt.Errorf("connect to postgres: %w", err)
	}
	log.Println("ledger: connected to PostgreSQL")
	UseDB(conn)
	closers = append(closers, conn.Close)

	opts, err := rediscache.Config()
	if err != nil {
		return err
	}
	rdb, err := rediscache.New(ctx, opts)
	if err != nil {
		log.Printf("ledger: redis unavailable, cache disabled: %v", err)
		return nil
	}
	log.Printf("ledger: connected to Redis %s (db %d)", opts.Addr, opts.DB)
	cache = rdb
	closers = append(closers, rdb.Close)
	return nil
}

// UseDB переключает хранилище на PostgreSQL с готовым подключением.
func UseDB(conn *sql.DB) {
	store = &postgresStore{db: conn}
}

func Close() {
	for i := len(closers) - 1; i >= 0; i-- {
		if err := closers[i](); err != nil {
			log.Printf("ledger close: %v", err)
		}
	}
	closers = nil
}
