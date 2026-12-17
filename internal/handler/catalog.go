package handler

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

type CatalogHandler struct {
	service *service.CatalogService
	config  *config.Config
}

func NewCatalogHandler(service *service.CatalogService, config *config.Config) *CatalogHandler {
	return &CatalogHandler{service: service, config: config}
}

func (h *CatalogHandler) RegisterRoutes(router *gin.RouterGroup) { router.GET("/models", h.list) }

func (h *CatalogHandler) list(c *gin.Context) {
	refresh, _ := strconv.ParseBool(c.Query("refresh"))
	ids, err := h.service.Visible(c.Request.Context(), identity(c), refresh)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}
	defaultImage := h.service.Preferred(identity(c), ids, true)
	defaultText := h.service.Preferred(identity(c), ids, false)
	data := make([]gin.H, 0, len(ids))
	for _, id := range ids {
		item := gin.H{"id": id, "object": "model", "created": 0, "owned_by": "chatgpt2api", "permission": []any{}, "root": id, "parent": nil}
		if id == "gpt-tts" || id == "gpt-transcribe" {
			item["type"] = "audio"
		}
		if service.IsImageModel(id) {
			item["type"] = "image"
			item["route"] = service.ImageRoute(id)
		}
		if id == defaultImage || id == defaultText {
			item["default"] = true
		}
		data = append(data, item)
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

func (h *CatalogHandler) RegisterAdmin(router *gin.RouterGroup) {
	router.GET("/auth/model-catalog", func(c *gin.Context) {
		refresh, _ := strconv.ParseBool(c.Query("refresh"))
		entries, partial, err := h.service.Snapshot(c.Request.Context(), refresh)
		if err != nil {
			writeError(c, 502, err)
			return
		}
		data := []service.ModelEntry{}
		seen := map[service.ModelEntry]bool{}
		for _, e := range entries {
			e.Account = 0
			e.RequestID = ""
			if e.ID == "auto" || seen[e] {
				continue
			}
			data = append(data, e)
			seen[e] = true
		}
		slices.SortFunc(data, func(a, b service.ModelEntry) int { return strings.Compare(a.ID, b.ID) })
		c.Header("Cache-Control", "no-store")
		c.JSON(200, gin.H{"data": data, "partial": partial})
	})
}
