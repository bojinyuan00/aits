package store

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Store struct{ db *gorm.DB }

func New(pool *sql.DB) (*Store, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, errors.New("database initialization failed")
	}
	return &Store{db: db}, nil
}

// CheckVersion 使用网关自己的连接，只读检查。未建迁移表时不能自动建表。
func (s *Store) CheckVersion(ctx context.Context, want int64) error {
	var current int64
	err := s.db.WithContext(ctx).Raw("SELECT COALESCE(MAX(version_id),0) FROM goose_db_version WHERE is_applied").Row().Scan(&current)
	if err != nil || current != want {
		return errors.New("database not ready or migration version mismatch")
	}
	return nil
}

// Sweep 只适用于单实例。两个表不一致时回滚，不能把半条记录当作已收尾。
func (s *Store) Sweep(ctx context.Context) error {
	inconsistent := errors.New("inconsistent unfinished records")
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var requests, attempts, pending int64
		// 同一语句的主查询看到更新前的快照，也能发现关联请求已结束的在途尝试。
		err := tx.Raw(`WITH interrupted AS (
   UPDATE gateway_requests SET status='failed', error_code='gateway_interrupted', finished_at=now()
   WHERE status='in_progress' RETURNING id
  ), closed AS (
   UPDATE upstream_attempts SET outcome='gateway_interrupted', usage_status='missing',
    finished_at=now(),prompt_tokens=NULL,completion_tokens=NULL,total_tokens=NULL,
    usage_detail=NULL,usage_chunk_count=0
   WHERE outcome='in_progress' AND gateway_request_id IN (SELECT id FROM interrupted)
   RETURNING id
  ) SELECT (SELECT count(*) FROM interrupted), (SELECT count(*) FROM closed),
   (SELECT count(*) FROM upstream_attempts WHERE outcome='in_progress')`).Row().Scan(&requests, &attempts, &pending)
		if err != nil {
			return errors.New("startup sweep failed")
		}
		if requests != attempts || pending != attempts {
			return inconsistent
		}
		return nil
	})
	if err != nil && !errors.Is(err, inconsistent) {
		return errors.New("startup sweep failed")
	}
	return err
}
