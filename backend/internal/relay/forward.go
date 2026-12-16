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
	req, err := x.h.client.Request(parent, body, stream)
	if err != nil {
		x.end(store.Failed, store.InternalError, string(apierror.Internal))
		return
	}
	limit, phase := x.h.cfg.NonStreamTimeout, nonStreamLimit
	expected := "application/json"
	if stream {
		limit, phase = x.h.cfg.StreamMaxDuration, streamLimit
		expected = "text/event-stream"
	}
	bounded, stop := context.WithTimeoutCause(parent, limit, phase)
	defer stop()
	ctx, cancel := context.WithCancelCause(bounded)
	// 提前返回时先取消再关体，正常 EOF 时 Transport 已处理连接复用。
	var resp *http.Response
	defer func() {
		cancel(nil)
		if resp != nil {
			_ = resp.Body.Close()
		}
	}()
	var header *phaseTimer
	if stream {
		header = startTimer(x.h.cfg.StreamHeaderTimeout, cancel, headerTimeout)
		defer header.stop()
	}
	resp, err = x.h.client.Do(ctx, req)
	if header != nil {
		header.stop()
	}
	if err != nil {
		x.transportError(ctx, err)
		return
	}
	if x.cancelled(ctx) {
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
	if x.cancelled(ctx) {
		return
	}
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Type")) != 1 ||
		err != nil || media != expected || response == nil {
		x.end(store.Failed, store.InvalidResponse, string(apierror.Upstream))
		return
	}
	if stream {
		x.stream(ctx, parent, cancel, response)
		return
	}
	x.nonstream(ctx, parent, response, stop)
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
	case x.cancelled(ctx):
		return
	case errors.As(err, &e) && e.Timeout():
		x.end(store.Failed, store.Timeout, string(apierror.Timeout))
	case x.streaming:
		x.end(store.Failed, store.StreamInterrupted, string(apierror.Interrupted))
	default:
		x.end(store.Failed, store.ConnectionError, string(apierror.Upstream))
	}
}
