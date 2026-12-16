package relay

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/store"
)

// 响应体已 Flush，返回处理器之前仍有机会在分块结束块之前提交终态。
func (x *exchange) finish(parent context.Context, start time.Time) {
	result := x.result
	args := []any{"request_id", x.req.ID, "endpoint", x.req.Endpoint, "status", result.Status}
	if result.HTTPStatus != nil {
		args = append(args, "http_status", *result.HTTPStatus)
	}
	if x.req.Stream != nil {
		args = append(args, "is_stream", *x.req.Stream)
	}
	if result.Code != "" {
		args = append(args, "error_code", result.Code)
	}
	if x.timeoutPhase != "" {
		args = append(args, "timeout_phase", x.timeoutPhase)
	}
	if result.Outcome == store.HTTPError {
		args = append(args, "error_body_bytes", x.errorBodyBytes)
	}
	if x.writeStage != "" {
		args = append(args, "write_stage", x.writeStage, "write_failure", x.writeFailure)
	}
	if x.rowID != 0 {
		budget := x.h.cfg.FinalWriteBudget
		_ = http.NewResponseController(x.w).SetWriteDeadline(time.Now().Add(budget + x.h.cfg.ClientWriteTimeout))
		db, cancel := context.WithTimeout(context.WithoutCancel(parent), budget)
		defer cancel()
		if err := x.h.db.Finish(db, x.rowID, result); err != nil {
			x.h.log.Error("final write unconfirmed", "request_id", x.req.ID, "outcome", result.Outcome,
				"prompt_tokens", result.Prompt, "completion_tokens", result.Completion, "total_tokens", result.Total)
		}
		args = append(args, "outcome", result.Outcome, "upstream_name", x.h.cfg.Models[0].Upstream)
	}
	args = append(args, "elapsed_ms", time.Since(start).Milliseconds())
	x.h.log.Info("request finished", args...)
}

// end 只接受第一个终态。定时器只取消上游上下文，不直接修改请求状态。
func (x *exchange) end(status, outcome, code string) {
	if x.result.Status != "" {
		return
	}
	x.result.Status, x.result.Outcome, x.result.Code = status, outcome, code
}

// complete 只在 Handle 退栈时执行一次。错误写出再失败也不能改写首因。
func (x *exchange) complete(parent context.Context) {
	if recover() != nil {
		outcome := x.result.Outcome
		if x.rowID != 0 && outcome == "" {
			outcome = store.InternalError
		}
		x.end(store.Failed, outcome, string(apierror.Internal))
	}
	if x.result.Status != store.Failed && x.result.Status != store.Rejected {
		return
	}
	code := apierror.Code(x.result.Code)
	if x.committed {
		if x.streaming && parent.Err() == nil && x.writeStage == "" {
			x.send(parent, 0, code.Frame(x.req.ID))
		}
		return
	}
	status := code.Status()
	switch code {
	case apierror.UpstreamInvalid:
		// 400 和 422 共用错误码，保留上游的原状态。
		status = *x.result.UpstreamStatus
	case apierror.RateLimited:
		if x.retryAfter != "" {
			x.w.Header().Set("Retry-After", x.retryAfter)
		}
	case apierror.Key:
		x.w.Header().Set("WWW-Authenticate", "Bearer")
	case apierror.Method:
		x.w.Header().Set("Allow", "POST")
	case apierror.Timeout:
		x.w.Header().Set("X-Should-Retry", "false")
	}
	x.send(parent, status, code.Body(x.req.ID))
}

// send 对每一帧重设写出期限。status 为 0 时仅写后续帧。
func (x *exchange) send(ctx context.Context, status int, body []byte) bool {
	ctrl := http.NewResponseController(x.w)
	if err := ctrl.SetWriteDeadline(time.Now().Add(x.h.cfg.ClientWriteTimeout)); err != nil {
		return x.writeFailed(ctx, "deadline", err)
	}
	if status != 0 {
		if x.streaming && status == http.StatusOK {
			x.w.Header().Set("Content-Type", "text/event-stream")
			x.w.Header().Set("Cache-Control", "no-cache")
			x.w.Header().Set("X-Accel-Buffering", "no")
		} else {
			x.w.Header().Set("Content-Type", "application/json")
		}
		x.w.WriteHeader(status)
		x.result.HTTPStatus = &status
		x.committed = true
	}
	if len(body) > 0 {
		if _, err := x.w.Write(body); err != nil {
			return x.writeFailed(ctx, "write", err)
		}
	}
	if err := ctrl.Flush(); err != nil {
		return x.writeFailed(ctx, "flush", err)
	}
	return true
}

func (x *exchange) writeFailed(ctx context.Context, stage string, err error) bool {
	x.writeStage, x.writeFailure = stage, store.ClientCancelled
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		x.writeFailure = store.ClientWriteTimeout
	}
	// 普通帧阻塞期间上游期限可能先到。已完成的上游和错误帧沿用既有结果。
	if x.result.Status == "" && x.result.Outcome == "" && errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		x.cancelled(ctx)
		return false
	}
	outcome := store.Cancelled
	if x.result.Outcome == store.Completed {
		outcome = store.Completed
	}
	x.end(store.Cancelled, outcome, x.writeFailure)
	return false
}
