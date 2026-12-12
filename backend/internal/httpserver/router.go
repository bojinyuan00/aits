package httpserver

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

func Router(ready func(context.Context) bool) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	engine.RedirectFixedPath = false
	engine.HandleMethodNotAllowed = true
	engine.GET("/healthz", func(c *gin.Context) {
		if !ready(c.Request.Context()) {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return engine
}
