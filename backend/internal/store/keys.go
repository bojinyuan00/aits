package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) CreateKey(ctx context.Context, name, prefix string, digest []byte) (int64, error) {
	var id int64
	err := s.db.WithContext(ctx).Raw(`INSERT INTO access_keys (name,key_prefix,key_digest,status,created_at)
 VALUES (?,?,?,'active',now()) RETURNING id`, name, prefix, digest).Row().Scan(&id)
	return id, err
}

func (s *Store) RevokeKey(ctx context.Context, id int64) error {
	r := s.db.WithContext(ctx).Exec(`UPDATE access_keys SET status='revoked',revoked_at=now()
 WHERE id=? AND status='active'`, id)
	if r.Error != nil || r.RowsAffected != 1 {
		return errors.New("cannot revoke access key")
	}
	return nil
}

func (s *Store) ActiveKey(ctx context.Context, digest []byte) (int64, error) {
	var id int64
	err := s.db.WithContext(ctx).Raw("SELECT id FROM access_keys WHERE key_digest=? AND status='active'", digest).Row().Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}
