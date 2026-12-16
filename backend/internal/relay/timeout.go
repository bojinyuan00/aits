package relay

import (
	"context"
	"errors"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/store"
)

type timeoutPhase string

const (
	headerTimeout  timeoutPhase = "stream_header"
	idleTimeout    timeoutPhase = "stream_idle"
	streamLimit    timeoutPhase = "stream_max"
	nonStreamLimit timeoutPhase = "non_stream"
)

func (p timeoutPhase) Error() string { return string(p) }
func (p timeoutPhase) Unwrap() error { return context.DeadlineExceeded }

// 回调只竞争同一个出站 context 的取消原因。Stop 返回 false 时等待回调退出，
// 即使客户端断开已先关闭 ctx.Done，也不能据此认为回调已结束。
type phaseTimer struct {
	timer *time.Timer
	done  chan struct{}
}

func startTimer(d time.Duration, cancel context.CancelCauseFunc, phase error) *phaseTimer {
	done := make(chan struct{})
	timer := time.AfterFunc(d, func() {
		defer close(done)
		cancel(phase)
	})
	return &phaseTimer{timer, done}
}

func (t *phaseTimer) stop() {
	if t.timer != nil && !t.timer.Stop() {
		<-t.done
	}
	t.timer = nil
}

// 已触发的计时器不再复用，调用方通过 context 处理先到的原因。
func (t *phaseTimer) refresh(d time.Duration) bool {
	if t.timer == nil {
		return false
	}
	if !t.timer.Stop() {
		<-t.done
		t.timer = nil
		return false
	}
	t.timer.Reset(d)
	return true
}

func (x *exchange) cancelled(ctx context.Context) bool {
	if ctx.Err() == nil {
		return false
	}
	cause := context.Cause(ctx)
	if errors.Is(cause, context.DeadlineExceeded) {
		errors.As(cause, &x.timeoutPhase)
		x.end(store.Failed, store.Timeout, string(apierror.Timeout))
	} else {
		x.end(store.Cancelled, store.Cancelled, store.ClientCancelled)
	}
	return true
}
