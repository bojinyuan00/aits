package relay

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/accesskey"
	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/config"
	"github.com/bojinyuan00/aits/backend/internal/requestid"
	"github.com/bojinyuan00/aits/backend/internal/store"
	"github.com/bojinyuan00/aits/backend/internal/upstream"
)

type Handler struct {
	cfg    config.Config
	db     *store.Store
	client *upstream.Client
	log    *slog.Logger
}

func New(cfg config.Config, db *store.Store, client *upstream.Client, log *slog.Logger) *Handler {
	return &Handler{cfg, db, client, log}
}

type exchange struct {
	h                        *Handler
	w                        http.ResponseWriter
	req                      store.GatewayRequest
	result                   store.Result
	rowID                    int64
	committed, streaming     bool
	writeStage, writeFailure string
	errorBodyBytes           int64
	retryAfter               string
	timeoutPhase             timeoutPhase
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, routeError apierror.Code) {
	id := requestid.From(r.Context())
	w.Header().Set("X-Request-Id", id)
	path := strings.ReplaceAll(strings.ToValidUTF8(r.URL.Path, "�"), "\x00", "�")
	endpoint := []rune(path)
	x := exchange{h: h, w: w, req: store.GatewayRequest{ID: id, Started: time.Now().UTC(), Endpoint: string(endpoint[:min(len(endpoint), 256)])}}
	start := time.Now()
	// 只有请求 goroutine 能决定终态。上游资源先释放，再处理异常和错误帧，最后写库。
	defer x.finish(r.Context(), start)
	defer x.complete(r.Context())
	if routeError != "" {
		closeUnread(w, r)
		x.reject(r.Context(), routeError)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		closeUnread(w, r)
		x.reject(r.Context(), apierror.Media)
		return
	}
	digest := accesskey.Authorization(r.Header.Values("Authorization"))
	if digest == nil {
		closeUnread(w, r)
		x.reject(r.Context(), apierror.Key)
		return
	}
	auth, cancel := context.WithTimeout(r.Context(), h.cfg.DBOpTimeout)
	keyID, err := h.db.ActiveKey(auth, digest)
	cancel()
	if err != nil {
		closeUnread(w, r)
		x.databaseError(r.Context())
		return
	}
	if keyID == 0 {
		closeUnread(w, r)
		x.reject(r.Context(), apierror.Key)
		return
	}
	x.req.KeyID = &keyID
	body, code := x.readBody(r)
	if code == apierror.Invalid && r.Context().Err() != nil {
		x.end(store.Cancelled, "", store.ClientCancelled)
		return
	}
	if code == apierror.Internal {
		x.end(store.Failed, "", string(code))
		return
	}
	if code != "" {
		x.reject(r.Context(), code)
		return
	}
	model := h.cfg.Models[0]
	begin, cancel := context.WithTimeout(r.Context(), h.cfg.DBOpTimeout)
	rowID, err := h.db.Begin(begin, x.req, model.Upstream, model.UpstreamModel)
	cancel()
	if err != nil {
		x.databaseError(r.Context())
		return
	}
	x.rowID = rowID
	x.forward(r.Context(), body)
}

func closeUnread(w http.ResponseWriter, r *http.Request) {
	if r.Body != http.NoBody && r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
		_ = http.NewResponseController(w).SetReadDeadline(time.Now())
	}
}

func (x *exchange) databaseError(parent context.Context) {
	if errors.Is(parent.Err(), context.Canceled) {
		x.end(store.Cancelled, "", store.ClientCancelled)
		return
	}
	x.h.log.Error("database operation failed", "request_id", x.req.ID)
	x.end(store.Failed, "", string(apierror.Database))
}

func (x *exchange) reject(ctx context.Context, code apierror.Code) {
	x.end(store.Rejected, "", string(code))
	status := code.Status()
	record := x.result
	record.HTTPStatus = &status
	db, cancel := context.WithTimeout(context.WithoutCancel(ctx), x.h.cfg.DBOpTimeout)
	defer cancel()
	if x.h.db.Reject(db, x.req, record) != nil {
		x.h.log.Error("rejection record failed", "request_id", x.req.ID)
	}
}
