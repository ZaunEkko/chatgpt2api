package handler

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func Static(web fs.FS) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(404)
			return
		}
		name := strings.TrimPrefix(c.Request.URL.Path, "/")
		if strings.HasPrefix(name, "api/") || strings.HasPrefix(name, "v1/") || strings.HasPrefix(name, "assets/") {
			c.Status(404)
			return
		}
		if path.Ext(name) == "" {
			name = "index.html"
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "no-cache")
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
	}
}
