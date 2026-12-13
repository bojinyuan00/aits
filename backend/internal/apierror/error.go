package apierror

import (
	"encoding/json"
	"strings"
)

type Code string

const (
	Route           Code = "route_not_found"
	Method          Code = "method_not_allowed"
	Media           Code = "unsupported_media_type"
	Key             Code = "invalid_api_key"
	TooLarge        Code = "request_too_large"
	ReadTimeout     Code = "request_timeout"
	Invalid         Code = "invalid_request"
	Model           Code = "model_not_found"
	Database        Code = "service_unavailable"
	Interrupted     Code = "stream_interrupted"
	Timeout         Code = "upstream_timeout"
	UpstreamInvalid Code = "upstream_invalid_request"
	RateLimited     Code = "upstream_rate_limited"
	Upstream        Code = "upstream_error"
	Internal        Code = "internal_error"
)

func (code Code) Status() int {
	switch code {
	case Route, Model:
		return 404
	case Method:
		return 405
	case Media:
		return 415
	case Key:
		return 401
	case TooLarge:
		return 413
	case ReadTimeout:
		return 408
	case RateLimited:
		return 429
	case Invalid, UpstreamInvalid:
		return 400
	case Database:
		return 503
	case Timeout:
		return 504
	case Upstream, Interrupted:
		return 502
	default:
		return 500
	}
}

func (code Code) Body(id string) []byte {
	kind := "invalid_request_error"
	if code == RateLimited {
		kind = "rate_limit_error"
	} else if code.Status() >= 500 {
		kind = "server_error"
	}
	msg := strings.ReplaceAll(string(code), "_", " ")
	if id != "" {
		msg += " (request id: " + id + ")"
	}
	body, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": kind, "code": code, "param": nil}})
	return body
}

func (code Code) Frame(id string) []byte {
	frame := append([]byte("data: "), code.Body(id)...)
	return append(frame, '\n', '\n')
}
