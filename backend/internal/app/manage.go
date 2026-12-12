package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/accesskey"
	"github.com/bojinyuan00/aits/backend/internal/store"
)

type Admin struct {
	db      *store.Store
	closeDB func() error
}

func OpenAdmin(ctx context.Context, dsn string) (*Admin, error) {
	pool, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	db, err := store.New(pool)
	if err != nil {
		_ = pool.Close()
		return nil, err
	}
	return &Admin{db, pool.Close}, nil
}

func (a *Admin) Close() { _ = a.closeDB() }

func (a *Admin) CreateKey(ctx context.Context, name string) (int64, string, error) {
	key, prefix, digest := accesskey.Issue()
	id, err := a.db.CreateKey(ctx, name, prefix, digest)
	if err != nil {
		return 0, "", errors.New("cannot create access key")
	}
	return id, key, nil
}

func (a *Admin) RevokeKey(ctx context.Context, id int64) error { return a.db.RevokeKey(ctx, id) }

func (a *Admin) Show(ctx context.Context, id string, wait time.Duration) (json.RawMessage, int, error) {
	deadline := time.Now().Add(wait)
	for {
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		result, status, err := a.db.Snapshot(probe, id)
		cancel()
		if err != nil {
			return nil, 1, errors.New("cannot read request")
		}
		if status != "" && status != store.InProgress {
			return result, 0, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			if status == "" {
				return result, 2, nil
			}
			return result, 3, nil
		}
		select {
		case <-ctx.Done():
			return nil, 1, errors.New("lookup cancelled")
		case <-time.After(min(left, 50*time.Millisecond)):
		}
	}
}
