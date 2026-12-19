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
	viewer := identity(c)
	ids, err := h.service.Visible(c.Request.Context(), viewer, refresh)
	if err != nil {
		writeError(c, statusUpstreamFailed, err)
		return
	}
	defaultImage := h.service.Preferred(viewer, ids, true)
	defaultText := h.service.Preferred(viewer, ids, false)
	data := make([]gin.H, 0, len(ids))
	c.Header("Cache-Control", "private, no-store")
	external := c.FullPath() == "/v1/models" && viewer.Role != "admin"
	var recent map[string]string
	if c.FullPath() == "/api/studio/models" {
		recent = h.service.RecentModels(c.Request.Context(), viewer)
		if viewer.Role == "admin" && !slices.Contains(ids, "auto") && slices.ContainsFunc(ids, func(id string) bool {
			return service.APIModelScope(id) == "chat"
		}) {
			ids = append([]string{"auto"}, ids...)
		}
	}
	for _, id := range ids {
		scope := service.APIModelScope(id)
		if external && (scope == "" || !viewer.MayCall(scope)) {
			continue
		}
		item := gin.H{"id": id, "object": "model", "created": 0, "owned_by": "chatgpt2api", "permission": []any{}, "root": id, "parent": nil}
		// output_modalities is the field OpenAI-compatible clients read to
		// tell image models from chat models; type stays for older clients.
		if scope == "audio" {
			item["type"] = "audio"
		}
		if scope == "image" {
			item["type"] = "image"
			item["route"] = service.ImageRoute(id)
			item["output_modalities"] = []string{"image"}
		}
		if scope == "chat" {
			item["output_modalities"] = []string{"text"}
		}
		if id == defaultImage || id == defaultText {
			item["default"] = true
		}
		if recent[scope] == id || (id == "auto" && recent["chat"] == id) {
			item["recent"] = true
		}
		data = append(data, item)
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

func (h *CatalogHandler) RegisterAdmin(router *gin.RouterGroup) {
	router.GET("/auth/model-catalog", func(c *gin.Context) {
		refresh, _ := strconv.ParseBool(c.Query("refresh"))
		var entries []service.ModelEntry
		var partial bool
		var err error
		if plans := c.Query("text_plans"); plans != "" {
			entries, partial, err = h.service.ProbeText(c.Request.Context(), strings.Split(plans, ","))
		} else {
			entries, partial, err = h.service.Snapshot(c.Request.Context(), refresh)
		}
		if err != nil {
			writeError(c, statusUpstreamFailed, err)
			return
		}
		data := []service.ModelEntry{}
		seen := map[service.ModelEntry]bool{}
		for _, e := range entries {
			e.PublicID = service.PublicImageID(e)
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
