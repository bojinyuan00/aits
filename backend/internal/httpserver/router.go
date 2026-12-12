package httpserver

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/relay"
	"github.com/bojinyuan00/aits/backend/internal/requestid"
)

func Router(ready func(context.Context) bool, handler *relay.Handler, log *slog.Logger) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	engine.RedirectFixedPath = false
	engine.HandleMethodNotAllowed = true
	engine.Use(func(c *gin.Context) {
		defer func() {
			if recover() != nil {
				c.Abort()
				id := requestid.From(c.Request.Context())
				log.Error("http handler recovered", "request_id", id, "written", c.Writer.Written())
				if !c.Writer.Written() {
					if id != "" {
						c.Header("X-Request-Id", id)
					}
					c.Data(http.StatusInternalServerError, "application/json", apierror.Internal.Body(id))
				}
			}
		}()
		c.Next()
	})
	engine.GET("/healthz", func(c *gin.Context) {
		if !ready(c.Request.Context()) {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
	})
	dispatch := func(code apierror.Code) gin.HandlerFunc {
		return func(c *gin.Context) {
			id := requestid.From(c.Request.Context())
			if id == "" {
				return
			}
			handler.Handle(writer{c.Writer}, c.Request, code)
			// 提交前取消时，写库和日志已结束。接管并关闭 HTTP/1.1 连接，
			// 避免 Gin 和 net/http 在返回时向仍可读的客户端补发空的 200。
			if !c.Writer.Written() && c.Request.ProtoMajor == 1 {
				conn, _, err := c.Writer.Hijack()
				if err != nil {
					log.Error("connection abort failed", "request_id", id)
					return
				}
				_ = conn.Close()
			}
		}
	}
	engine.POST("/v1/chat/completions", dispatch(""))
	engine.NoRoute(dispatch(apierror.Route))
	engine.NoMethod(dispatch(apierror.Method))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") || r.URL.Path == "/v1" {
			ctx, ok := newRequest(r.Context())
			if !ok {
				log.Error("request id generation failed")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write(apierror.Internal.Body(""))
				return
			}
			r = r.WithContext(ctx)
		}
		engine.ServeHTTP(w, r)
	})
}

// 标识生成先于 Gin 分派，随机源异常时不能把 panic 原文传给标准库日志。
func newRequest(parent context.Context) (ctx context.Context, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return requestid.New(parent), true
}
