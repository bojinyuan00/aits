package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type writer struct{ gin.ResponseWriter }

func (w writer) Unwrap() http.ResponseWriter {
	return w.ResponseWriter.(interface{ Unwrap() http.ResponseWriter }).Unwrap()
}

// Gin 的 Flush 不返回错误。先让 Gin 记录提交状态，再向底层查询写出结果。
func (w writer) FlushError() error {
	w.WriteHeaderNow()
	return http.NewResponseController(w.Unwrap()).Flush()
}

// WriteHeader 同步提交，relay 的提交标志与 Gin.Written 一致。
func (w writer) WriteHeader(status int) {
	w.ResponseWriter.WriteHeader(status)
	w.WriteHeaderNow()
}
