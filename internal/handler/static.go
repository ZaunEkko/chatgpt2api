package handler

import (
	"bytes"
	"crypto/sha256"
	"fmt"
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
	assets := map[string]string{}
	for _, name := range []string{"index.js", "index.css", "brand.png"} {
		data, err := fs.ReadFile(web, name)
		if err != nil {
			panic(err)
		}
		hash := sha256.Sum256(data)
		url := fmt.Sprintf("static/%x/%s", hash[:12], name)
		assets[url] = name
		page = bytes.ReplaceAll(page, []byte("/"+name+`"`), []byte("/"+url+`"`))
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
		cache := "no-cache"
		if asset, ok := assets[name]; ok {
			name = asset
			cache = "public, max-age=31536000, immutable"
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", cache)
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
	}
}
