package relay

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/sse"
	"github.com/bojinyuan00/aits/backend/internal/store"
)

func (x *exchange) stream(ctx, parent context.Context, cancel context.CancelCauseFunc, body io.Reader) {
	x.streaming = true
	if !x.send(ctx, http.StatusOK, nil) {
		return
	}
	timeout := x.h.cfg.StreamIdleTimeout
	idle := startTimer(timeout, cancel, idleTimeout)
	defer idle.stop()
	decoder := sse.New(1<<20, 1<<20)
	buf := make([]byte, 32<<10)
	for !x.cancelled(ctx) {
		n, err := body.Read(buf)
		for p := buf[:n]; len(p) > 0; {
			if x.cancelled(ctx) {
				return
			}
			frame, rest := decoder.Next(p)
			p = rest
			if x.cancelled(ctx) {
				return
			}
			switch decoder.Reason() {
			case sse.Invalid:
				x.end(store.Failed, store.InvalidResponse, string(apierror.Upstream))
				return
			case sse.UpstreamError:
				x.end(store.Failed, store.StreamInterrupted, string(apierror.Upstream))
				return
			case sse.Done:
				x.result.Outcome = store.Completed
				cancel(nil)
				if x.send(parent, 0, frame) {
					x.end(store.Succeeded, store.Completed, "")
				}
				return
			}
			if frame == nil {
				continue
			}
			if frame[0] != ':' && x.result.FirstEventAt == nil {
				now := time.Now().UTC()
				x.result.FirstEventAt = &now
			}
			if u, count := decoder.Usage(); count > x.result.Count {
				x.setUsage(u, count)
			}
			if !x.send(ctx, 0, frame) {
				return
			}
			// 只在完整帧成功 Flush 后重置。已触发的旧计时器不能复用。
			if !idle.refresh(timeout) {
				x.cancelled(ctx)
				return
			}
		}
		if err != nil {
			decoder.End()
			x.transportError(ctx, err)
			return
		}
	}
}
