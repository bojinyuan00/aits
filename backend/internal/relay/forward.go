package relay

import (
	"context"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/store"
	"github.com/bojinyuan00/aits/backend/internal/usage"
)

func (x *exchange) forward(parent context.Context, body []byte) {
	stream := *x.req.Stream
	limit := x.h.cfg.NonStreamTimeout
	expected := "application/json"
	if stream {
		limit = x.h.cfg.StreamMaxDuration
		expected = "text/event-stream"
	}
	bounded, stop := context.WithTimeout(parent, limit)
	defer stop()
	ctx, cancel := context.WithCancelCause(bounded)
	var header *time.Timer
	if stream {
		header = time.AfterFunc(x.h.cfg.StreamHeaderTimeout, func() { cancel(context.DeadlineExceeded) })
		defer header.Stop()
	}
	resp, err := x.h.client.Send(ctx, body, stream)
	// 提前返回时先取消，避免 Go 1.27 为复用连接而在 Close 后继续排空。
	// 正常 EOF 时 Transport 已处理连接复用，取消不会关闭已归还的连接。
	defer func() {
		cancel(nil)
		if resp != nil {
			_ = resp.Body.Close()
		}
	}()
	if header != nil && !header.Stop() {
		<-ctx.Done()
	}
	if err != nil {
		x.transportError(ctx, err)
		return
	}
	if ctx.Err() != nil {
		x.transportError(ctx, ctx.Err())
		return
	}
	now := time.Now().UTC()
	x.result.HeaderAt = &now
	status := resp.StatusCode
	x.result.UpstreamStatus = &status
	if ids := resp.Header.Values("X-Request-Id"); len(ids) == 1 {
		id := []rune(strings.ToValidUTF8(strings.ReplaceAll(ids[0], "\x00", ""), "�"))
		value := string(id[:min(len(id), 256)])
		if value != "" {
			x.result.UpstreamID = &value
		}
	}
	response := newResponseBody(resp)
	if response != nil {
		defer response.closeDecoder()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		x.httpError(resp, response, cancel)
		return
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Type")) != 1 ||
		err != nil || media != expected || response == nil {
		x.end(store.Failed, store.InvalidResponse, string(apierror.Upstream))
		return
	}
	if stream {
		x.stream(ctx, cancel, response)
		return
	}
	x.nonstream(ctx, response)
}

func (x *exchange) setUsage(u usage.Usage, count int) {
	x.result.Prompt, x.result.Completion, x.result.Total = u.Prompt, u.Completion, u.Total
	x.result.Count, x.result.Detail = count, u.Detail
	if u.Oversized {
		x.h.log.Warn("usage detail too large", "request_id", x.req.ID)
	}
}

func (x *exchange) transportError(ctx context.Context, err error) {
	var e net.Error
	switch {
	case errors.Is(context.Cause(ctx), context.DeadlineExceeded):
		x.end(store.Failed, store.Timeout, string(apierror.Timeout))
	case ctx.Err() != nil:
		x.end(store.Cancelled, store.Cancelled, store.ClientCancelled)
	case errors.As(err, &e) && e.Timeout():
		x.end(store.Failed, store.Timeout, string(apierror.Timeout))
	case x.streaming:
		x.end(store.Failed, store.StreamInterrupted, string(apierror.Interrupted))
	default:
		x.end(store.Failed, store.ConnectionError, string(apierror.Upstream))
	}
}
