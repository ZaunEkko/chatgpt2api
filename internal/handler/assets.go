package handler

import (
	"net/http"
	"strings"

	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *ImageHandler) RegisterAssets(engine *gin.Engine, api *gin.RouterGroup, auth *service.AuthService) {
	read := func(c *gin.Context) {
		ctx := c.Request.Context()
		id := c.Param("asset")
		var rel string
		c.Header("Cache-Control", "private, no-store")
		c.Header("Referrer-Policy", "no-referrer")
		if c.GetHeader("Authorization") != "" || c.GetHeader("x-api-key") != "" || c.Query("sig") == "" {
			viewer, err := assetViewer(c, auth)
			if err != nil {
				c.AbortWithStatus(401)
				return
			}
			file, err := h.service.Asset(ctx, id, viewer)
			if err != nil {
				c.AbortWithStatus(404)
				return
			}
			rel = file.Path
			// Always recheck access, including on conditional requests. A
			// shared link must never outlive its expiry or revocation.
			c.Header("Cache-Control", "private, no-cache")
			c.Header("Vary", "Cookie, Authorization, X-Api-Key")
		} else {
			file, err := h.service.OpenLink(ctx, id, c.Request.URL.Query())
			if err != nil {
				c.AbortWithStatus(403)
				return
			}
			rel = file.Path
		}
		c.Params = append(c.Params, gin.Param{Key: "path", Value: rel})
		if c.Query("thumbnail") == "true" {
			h.thumbnail(c)
			return
		}
		h.image(c)
	}
	engine.GET("/assets/:asset", read)
	engine.HEAD("/assets/:asset", read)
	// Old unowned paths and gallery originals belong to the administrator.
	gallery := func(c *gin.Context) {
		viewer, err := assetViewer(c, auth)
		if err != nil || viewer.Role != "admin" {
			c.AbortWithStatus(404)
			return
		}
		c.Header("Cache-Control", "private, no-cache")
		c.Header("Vary", "Cookie, Authorization, X-Api-Key")
		c.Next()
	}
	engine.GET("/images/*path", gallery, h.image)
	engine.GET("/image-thumbnails/*path", gallery, h.thumbnail)
	api.POST("/assets/:asset/link", func(c *gin.Context) {
		var body struct {
			TTL int `json:"ttl_seconds" binding:"min=1,max=604800"`
		}
		body.TTL = 3600
		if c.Request.ContentLength != 0 && c.ShouldBindJSON(&body) != nil {
			c.AbortWithStatus(400)
			return
		}
		ctx := c.Request.Context()
		file, err := h.service.Asset(ctx, c.Param("asset"), identity(c))
		if err != nil {
			c.AbortWithStatus(404)
			return
		}
		link, err := h.service.Link(ctx, file, requestBaseURL(c), body.TTL)
		writeResult(c, gin.H{"url": link, "expires_in": body.TTL}, err)
	})
	api.DELETE("/assets/:asset/links", func(c *gin.Context) {
		ctx := c.Request.Context()
		file, err := h.service.Asset(ctx, c.Param("asset"), identity(c))
		if err != nil {
			c.AbortWithStatus(404)
			return
		}
		writeResult(c, gin.H{"ok": true}, h.service.Revoke(ctx, file))
	})
}

func assetViewer(c *gin.Context, auth *service.AuthService) (service.Identity, error) {
	authorization := c.GetHeader("Authorization")
	if authorization == "" && c.GetHeader("x-api-key") != "" {
		authorization = "Bearer " + c.GetHeader("x-api-key")
	}
	if authorization == "" {
		value, err := c.Cookie("chatgpt2api_session")
		if err != nil {
			return service.Identity{}, err
		}
		return auth.SessionIdentity(c.Request.Context(), value)
	}
	return auth.Authenticate(c.Request.Context(), authorization, false)
}

func setAssetCookie(c *gin.Context, value string, age int) {
	c.SetSameSite(http.SameSiteStrictMode)
	secure := c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
	c.SetCookie("chatgpt2api_session", value, age, "/", "", secure, true)
}
