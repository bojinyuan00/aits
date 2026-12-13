package relay

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/store"
)

const errorBodyLimit = 64 << 10

func (x *exchange) httpError(resp *http.Response, body *responseBody, cancel context.CancelCauseFunc) {
	// 请求上下文已交给 Transport，取消它才能打断正在阻塞的 Read。
	timer := time.AfterFunc(x.h.cfg.ErrorBodyReadTimeout, func() { cancel(context.DeadlineExceeded) })
	defer timer.Stop()
	code := apierror.Upstream
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		code = apierror.UpstreamInvalid
	case http.StatusRequestTimeout:
		code = apierror.Timeout
	case http.StatusTooManyRequests:
		code = apierror.RateLimited
		if values := resp.Header.Values("Retry-After"); len(values) == 1 {
			value := strings.Trim(values[0], " \t")
			if validRetryAfter(value) {
				x.retryAfter = value
			}
		}
	}
	x.end(store.Failed, store.HTTPError, string(code))
	// 101 升级后 Body 直接代表连接，已脱离 Transport 的取消机制，不读取升级协议。
	if resp.StatusCode == http.StatusSwitchingProtocols || body == nil {
		return
	}
	// 限时、限量读取只统计长度。正文可能含有凭据，超时和中断不再改变终态。
	x.errorBodyBytes, _ = io.Copy(io.Discard, io.LimitReader(body, errorBodyLimit))
}

func validRetryAfter(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	// 秒数不转为机器整数，保留原值和前导零。
	if strings.Trim(value, "0123456789") == "" {
		return true
	}
	// ParseTime 还接受小数秒等宽松写法。按三种 HTTP 日期格式回写，排除这些扩展。
	t, err := http.ParseTime(value)
	if err != nil {
		return false
	}
	return value == t.Format(http.TimeFormat) || value == t.Format("Monday, 02-Jan-06 15:04:05 GMT") ||
		value == t.Format(time.ANSIC)
}
