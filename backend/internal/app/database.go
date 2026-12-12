package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/bojinyuan00/aits/backend/internal/migrations"
)

func connect(ctx context.Context, dsn string) (*sql.DB, error) {
	opts, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	pool := stdlib.OpenDB(*opts)
	pool.SetMaxOpenConns(8)
	pool.SetMaxIdleConns(2)
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for delay := 100 * time.Millisecond; ; delay = min(delay*2, time.Second) {
		if pool.PingContext(startup) == nil {
			return pool, nil
		}
		select {
		case <-startup.Done():
			_ = pool.Close()
			return nil, errors.New("database unavailable")
		case <-time.After(delay):
		}
	}
}

func Migrate(ctx context.Context, dsn string) error {
	pool, err := connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = pool.Close() }()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return migrations.Up(ctx, pool)
}
