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
	// Immutable URLs keep an HTML update from loading a previous release's
	// JavaScript or CSS through a browser or reverse proxy cache.
	page, err := fs.ReadFile(web, "index.html")
	if err != nil {
		panic(err)
	}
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
		if name == "index.html" {
			c.Header("Cache-Control", "no-store")
			http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(page))
			return
		}
		if !fs.ValidPath(name) || !strings.HasPrefix(name, "static/") {
			c.Status(404)
			return
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
	}
}
