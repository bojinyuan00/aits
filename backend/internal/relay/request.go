package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
)

func (x *exchange) readBody(r *http.Request) ([]byte, apierror.Code) {
	ctrl := http.NewResponseController(x.w)
	if ctrl.SetReadDeadline(time.Now().Add(x.h.cfg.RequestBodyReadTimeout)) != nil {
		return nil, apierror.Internal
	}
	body, err := io.ReadAll(http.MaxBytesReader(x.w, r.Body, 10<<20))
	if err != nil {
		// 失败后不再复用连接。保留读期限，避免收尾时继续等未上传的字节。
		x.w.Header().Set("Connection", "close")
		var limit *http.MaxBytesError
		var timeout net.Error
		switch {
		case errors.As(err, &limit):
			return nil, apierror.TooLarge
		case errors.As(err, &timeout) && timeout.Timeout():
			return nil, apierror.ReadTimeout
		default:
			return nil, apierror.Invalid
		}
	}
	_ = ctrl.SetReadDeadline(time.Time{})
	if !utf8.Valid(body) {
		return nil, apierror.Invalid
	}
	fields := decodeObject(body)
	var model string
	var stream bool
	if json.Unmarshal(fields["model"], &model) != nil || strings.TrimSpace(model) == "" {
		return nil, apierror.Invalid
	}
	if raw, ok := fields["stream"]; ok {
		if string(raw) == "null" || json.Unmarshal(raw, &stream) != nil {
			return nil, apierror.Invalid
		}
	}
	var messages []json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 {
		return nil, apierror.Invalid
	}
	// PostgreSQL 的 text 无法表示 NUL。仅替换记录值，路由仍用原值精确匹配。
	recordedModel := strings.ReplaceAll(model, "\x00", "�")
	x.req.Model = &recordedModel
	x.req.Stream = &stream
	mapping := x.h.cfg.Models[0]
	if model != mapping.Name {
		return nil, apierror.Model
	}
	fields["model"], _ = json.Marshal(mapping.UpstreamModel)
	rewritten, err := json.Marshal(fields)
	if err != nil {
		return nil, apierror.Internal
	}
	return rewritten, ""
}

// 顶层键先解码再判重，转义拼写不能绕开 model 和 stream 的唯一性。
func decodeObject(body []byte) map[string]json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if open, err := decoder.Token(); err != nil || open != json.Delim('{') {
		return nil
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil
		}
		if _, duplicate := fields[name]; duplicate && (name == "model" || name == "stream") {
			return nil
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return nil
		}
		fields[name] = raw
	}
	if closeToken, err := decoder.Token(); err != nil || closeToken != json.Delim('}') {
		return nil
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil
	}
	return fields
}
