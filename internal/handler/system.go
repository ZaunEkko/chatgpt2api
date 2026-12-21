package handler

import (
	"errors"
	"net/http"
	"slices"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

type SystemHandler struct {
	config      *config.Config
	proxy       *service.ProxyService
	catalog     *service.CatalogService
	recommended map[string]any
}

func NewSystemHandler(config *config.Config, proxy *service.ProxyService, catalog *service.CatalogService, recommended map[string]any) *SystemHandler {
	return &SystemHandler{config: config, proxy: proxy, catalog: catalog, recommended: recommended}
}

func (h *SystemHandler) RegisterVersion(router *gin.Engine) {
	router.GET("/version", h.version)
	// Public: the web app reads it before sign-in to choose landing or login.
	router.GET("/site", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"landing_page": h.config.Landing(), "version": h.config.Version})
	})
	router.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok", "version": h.config.Version}) })
}

func (h *SystemHandler) RegisterRoutes(router *gin.RouterGroup) {
	router.GET("/settings", h.settings)
	router.POST("/settings", h.updateSettings)
	router.POST("/proxy/test", h.testProxy)
	router.POST("/proxy/clearance/test", h.testClearance)
}

func (h *SystemHandler) testProxy(c *gin.Context) {
	var body ProxyTestRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": h.proxy.Test(c.Request.Context(), body.URL)})
}
func (h *SystemHandler) testClearance(c *gin.Context) {
	var body ClearanceTestRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	bundle, err := h.proxy.RefreshClearance(c.Request.Context(), body.TargetURL)
	if err != nil {
		writeResult(c, nil, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": gin.H{"ok": true, "cookie_count": len(bundle.Cookies), "expires_at": bundle.ExpiresAt}})
}

func (h *SystemHandler) version(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"version": h.config.Version})
}

func (h *SystemHandler) settings(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"config": h.config.Public(), "recommended": h.recommended})
}

func (h *SystemHandler) updateSettings(c *gin.Context) {
	var body map[string]any
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("设置内容格式不正确"))
		return
	}
	current := h.config.Public()
	var entries []service.ModelEntry
	for key, expected := range map[string][2]string{
		"image_model_name":            {"image", ""},
		"default_upstream_model_name": {"", "web"},
		"image_codex_model":           {"controller", "codex"},
		"image_codex_image_model":     {"image", "codex"},
	} {
		raw, provided := body[key]
		if !provided {
			continue
		}
		value, ok := raw.(string)
		if !ok {
			writeError(c, 400, errors.New("模型名称无效"))
			return
		}
		if value == "" || value == current[key] || (key == "default_upstream_model_name" && value == "auto") {
			continue
		}
		if entries == nil {
			var err error
			entries, _, err = h.catalog.Snapshot(c.Request.Context(), false)
			if err != nil {
				writeError(c, statusUpstreamFailed, err)
				return
			}
		}
		if !slices.ContainsFunc(entries, func(e service.ModelEntry) bool {
			if key == "image_model_name" {
				return e.Type == "image" && e.ID == service.CanonicalModel(value) && e.Route == service.ImageRoute(value) && service.PublicImageID(e) == value
			}
			return e.ID == value && e.Type == expected[0] && e.Route == expected[1]
		}) {
			writeError(c, 400, errors.New("所选模型当前不可用，请刷新模型列表"))
			return
		}
	}
	result, err := h.config.Update(body)
	if err == config.ErrRetention || errors.Is(err, config.ErrStorage) {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	writeResult(c, gin.H{"config": result}, err)
}

type ProxyTestRequest struct {
	URL string `json:"url"`
}
type ClearanceTestRequest struct {
	TargetURL string `json:"target_url" binding:"required"`
}
