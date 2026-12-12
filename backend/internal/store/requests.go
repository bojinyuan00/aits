package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

const (
	ClientCancelled    = "client_cancelled"
	ClientWriteTimeout = "client_write_timeout"
	Succeeded          = "succeeded"
	Rejected           = "rejected"
	Failed             = "failed"
	Cancelled          = "cancelled"
	InProgress         = "in_progress"
	Completed          = "completed"
	ConnectionError    = "connection_error"
	InvalidResponse    = "invalid_response"
	HTTPError          = "http_error"
	Timeout            = "timeout"
	StreamInterrupted  = "stream_interrupted"
	InternalError      = "internal_error"
	Missing            = "missing"
	Reported           = "upstream_reported"
)

type GatewayRequest struct {
	ID       string
	Endpoint string
	KeyID    *int64
	Model    *string
	Stream   *bool
	Started  time.Time
}

type Result struct {
	Status, Code, Outcome      string
	HTTPStatus, UpstreamStatus *int
	UpstreamID                 *string
	HeaderAt, FirstEventAt     *time.Time
	Prompt, Completion, Total  *int64
	Detail                     json.RawMessage
	Count                      int
}

func (s *Store) Reject(ctx context.Context, r GatewayRequest, result Result) error {
	return s.db.WithContext(ctx).Exec(`INSERT INTO gateway_requests
 (request_id,endpoint,access_key_id,model,is_stream,status,error_code,http_status,started_at,finished_at)
 VALUES (?,?,?,?,?,'rejected',?,?,?,now())`, r.ID, r.Endpoint, r.KeyID, r.Model, r.Stream, result.Code, result.HTTPStatus, r.Started).Error
}

func (s *Store) Begin(ctx context.Context, r GatewayRequest, upstream, model string) (int64, error) {
	var id int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Raw(`INSERT INTO gateway_requests
   (request_id,endpoint,access_key_id,model,is_stream,status,started_at)
   VALUES (?,?,?,?,?,'in_progress',?) RETURNING id`, r.ID, r.Endpoint, r.KeyID, r.Model, r.Stream, r.Started).Row().Scan(&id)
		if err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO upstream_attempts
   (gateway_request_id,attempt_no,upstream_name,upstream_model,outcome,started_at,usage_status)
   VALUES (?,1,?,?,'in_progress',clock_timestamp(),'pending')`, id, upstream, model).Error
	})
	return id, err
}

// Finish 同一事务内按固定顺序更新，任一行未命中都回滚。
func (s *Store) Finish(ctx context.Context, id int64, r Result) error {
	status := Missing
	if r.Count > 0 {
		status = Reported
	}
	var detail any
	if len(r.Detail) > 0 {
		detail = string(r.Detail)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a := tx.Exec(`UPDATE upstream_attempts SET outcome=?,status_code=?,upstream_request_id=?,
   response_header_at=?,first_event_at=?,finished_at=now(),usage_status=?,prompt_tokens=?,completion_tokens=?,
   total_tokens=?,usage_detail=?::jsonb,usage_chunk_count=?
   WHERE gateway_request_id=? AND outcome='in_progress'`, r.Outcome, r.UpstreamStatus, r.UpstreamID, r.HeaderAt, r.FirstEventAt,
			status, r.Prompt, r.Completion, r.Total, detail, r.Count, id)
		if a.Error != nil || a.RowsAffected != 1 {
			return errors.New("attempt update failed")
		}
		q := tx.Exec(`UPDATE gateway_requests SET status=?,error_code=NULLIF(?,''),http_status=?,finished_at=now()
   WHERE id=? AND status='in_progress'`, r.Status, r.Code, r.HTTPStatus, id)
		if q.Error != nil || q.RowsAffected != 1 {
			return errors.New("request update failed")
		}
		return nil
	})
}

// 单条查询保持快照一致。显式列出公开字段，避免后续新增的内部字段进入输出。
func (s *Store) Snapshot(ctx context.Context, requestID string) (json.RawMessage, string, error) {
	var data []byte
	var status string
	err := s.db.WithContext(ctx).Raw(`SELECT r.status,json_build_object(
 'request_id',r.request_id,'status',r.status,'error_code',r.error_code,'http_status',r.http_status,
 'endpoint',r.endpoint,'model',r.model,'is_stream',r.is_stream,'started_at',r.started_at,
 'finished_at',r.finished_at,'attempt_count',count(a.attempt_no),
 'attempts',coalesce(json_agg(a ORDER BY a.attempt_no) FILTER (WHERE a.attempt_no IS NOT NULL),'[]'))
 FROM gateway_requests r LEFT JOIN LATERAL (
 SELECT attempt_no,outcome,status_code,usage_status,prompt_tokens,completion_tokens,total_tokens,
 usage_chunk_count,usage_detail,started_at,response_header_at,first_event_at,finished_at
 FROM upstream_attempts WHERE gateway_request_id=r.id
 ) a ON true WHERE r.request_id=? GROUP BY r.id`, requestID).Row().Scan(&status, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage("null"), "", nil
	}
	return data, status, err
}
