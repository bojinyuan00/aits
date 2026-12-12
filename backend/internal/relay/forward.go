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
	defer cancel(nil)
	var header *time.Timer
	if stream {
		header = time.AfterFunc(x.h.cfg.StreamHeaderTimeout, func() { cancel(context.DeadlineExceeded) })
		defer header.Stop()
	}
	resp, err := x.h.client.Send(ctx, body, stream)
	if header != nil && !header.Stop() {
		<-ctx.Done()
	}
	if err != nil {
		x.transportError(ctx, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if ctx.Err() != nil {
		x.transportError(ctx, ctx.Err())
		return
	}
	now := time.Now().UTC()
	x.result.HeaderAt = &now
	x.result.UpstreamStatus = &resp.StatusCode
	if ids := resp.Header.Values("X-Request-Id"); len(ids) == 1 && ids[0] != "" {
		id := []rune(strings.ToValidUTF8(strings.ReplaceAll(ids[0], "\x00", ""), "�"))
		value := string(id[:min(len(id), 256)])
		x.result.UpstreamID = &value
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		code := apierror.Upstream
		if resp.StatusCode == http.StatusRequestTimeout {
			code = apierror.Timeout
		}
		x.end(store.Failed, store.HTTPError, string(code))
		return
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != 200 || err != nil || media != expected || resp.Header.Get("Content-Encoding") != "" {
		x.end(store.Failed, store.InvalidResponse, string(apierror.Upstream))
		return
	}
	if stream {
		x.stream(ctx, cancel, resp.Body)
		return
	}
	x.nonstream(ctx, resp.Body)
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
