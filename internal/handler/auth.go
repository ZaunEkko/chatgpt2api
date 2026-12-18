package handler

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

type AuthHandler struct {
	service *service.AuthService
	version string
}

func NewAuthHandler(service *service.AuthService, version string) *AuthHandler {
	return &AuthHandler{service: service, version: version}
}

func (h *AuthHandler) RegisterLogin(router *gin.Engine) {
	router.POST("/auth/login", h.login)
	router.POST("/auth/logout", func(c *gin.Context) { setAssetCookie(c, "", -1); c.JSON(200, gin.H{"ok": true}) })
}

func (h *AuthHandler) RegisterRoutes(router *gin.RouterGroup) {
	router.GET("/auth/users", h.list)
	router.POST("/auth/users", h.create)
	router.POST("/auth/users/:keyID", h.update)
	router.DELETE("/auth/users/:keyID", h.delete)
}

func (h *AuthHandler) login(c *gin.Context) {
	identity, err := h.service.Authenticate(c.Request.Context(), c.GetHeader("Authorization"), true)
	if err != nil {
		writeError(c, http.StatusUnauthorized, service.ErrUnauthorized)
		return
	}
	setAssetCookie(c, h.service.WebSession(identity, time.Now().Add(24*time.Hour).Unix()), 86400)
	c.JSON(http.StatusOK, gin.H{"ok": true, "version": h.version, "role": identity.Role, "subject_id": identity.ID, "name": identity.Name})
}

func (h *AuthHandler) list(c *gin.Context) {
	items, err := h.service.List(c.Request.Context())
	writeResult(c, gin.H{"items": toAPIKeyResponses(items)}, err)
}

func (h *AuthHandler) create(c *gin.Context) {
	var body CreateAPIKeyRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请输入新的专用密钥"))
		return
	}
	if body.Plan == nil {
		body.Plan = []string{"free"}
	}
	if body.Route == nil {
		body.Route = []string{"web"}
	}
	if body.Key == "" {
		b := make([]byte, 32)
		rand.Read(b)
		body.Key = "sk-" + base64.RawURLEncoding.EncodeToString(b)
	}
	models, err := service.NormalizeGrants(body.AllowedModels)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	item, err := h.service.Create(c.Request.Context(), body.Name, body.Key, body.Plan, body.Route, models, body.KeyLimits)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	items, err := h.service.List(c.Request.Context())
	writeResult(c, gin.H{"key": body.Key, "item": toAPIKeyResponse(item), "items": toAPIKeyResponses(items)}, err)
}

func (h *AuthHandler) update(c *gin.Context) {
	var body UpdateAPIKeyRequest
	if err := c.ShouldBindJSON(&body); err != nil || body.Name == nil && body.Enabled == nil && body.Key == nil && len(body.Plan) == 0 && len(body.Route) == 0 && body.AllowedModels == nil && body.External == nil && body.DailyAudio == nil && body.DailyChats == nil && body.DailyImages == nil && body.MaxParallel == nil {
		writeError(c, http.StatusBadRequest, errors.New("还没有检测到改动，请修改后再保存"))
		return
	}
	models, err := service.NormalizeGrants(body.AllowedModels)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	item, err := h.service.Update(c.Request.Context(), c.Param("keyID"), body.Name, body.Enabled, body.Key, body.Plan, body.Route, models, body.KeyLimits)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("这条用户密钥不存在，可能已经被删除"))
		return
	}
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	items, err := h.service.List(c.Request.Context())
	writeResult(c, gin.H{"item": toAPIKeyResponse(item), "items": toAPIKeyResponses(items)}, err)
}

func (h *AuthHandler) delete(c *gin.Context) {
	err := h.service.Delete(c.Request.Context(), c.Param("keyID"))
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("这条用户密钥不存在，可能已经被删除"))
		return
	}
	items, listErr := h.service.List(c.Request.Context())
	if err == nil {
		err = listErr
	}
	writeResult(c, gin.H{"items": toAPIKeyResponses(items)}, err)
}

func toAPIKeyResponse(item repository.APIKey) APIKeyResponse {
	grants := append([]string{}, item.AllowedModels...)
	for i, name := range grants {
		grants[i] = service.CanonicalModel(name)
	}
	return APIKeyResponse{External: service.ExternalScopes(item), DailyAudio: item.DailyAudio, DailyChats: item.DailyChats, DailyImages: item.DailyImages, MaxParallel: item.MaxParallel, ID: item.ID, Name: item.Name, Role: item.Role, AllowedModels: grants, Plan: strings.Split(item.Plan, ","), Route: strings.Split(item.Route, ","), Enabled: item.Enabled, CreatedAt: item.CreatedAt, LastUsedAt: item.LastUsedAt}
}

func toAPIKeyResponses(items []repository.APIKey) []APIKeyResponse {
	result := make([]APIKeyResponse, 0, len(items))
	for _, item := range items {
		result = append(result, toAPIKeyResponse(item))
	}
	return result
}

type APIKeyResponse struct {
	DailyAudio    int        `json:"daily_audio"`
	DailyChats    int        `json:"daily_chats"`
	External      []string   `json:"external"`
	DailyImages   int        `json:"daily_images"`
	MaxParallel   int        `json:"max_parallel"`
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Role          string     `json:"role"`
	AllowedModels []string   `json:"allowed_models"`
	Plan          []string   `json:"plan"`
	Route         []string   `json:"route"`
	Enabled       bool       `json:"enabled"`
	CreatedAt     time.Time  `json:"created_at"`
	LastUsedAt    *time.Time `json:"last_used_at"`
}
type CreateAPIKeyRequest struct {
	service.KeyLimits
	AllowedModels []string `json:"allowed_models"`
	Name          string   `json:"name"`
	Key           string   `json:"key"`
	Plan          []string `json:"plan" binding:"omitempty,min=1,dive,oneof=free plus team pro"`
	Route         []string `json:"route" binding:"omitempty,min=1,dive,oneof=web codex"`
}
type UpdateAPIKeyRequest struct {
	service.KeyLimits
	AllowedModels []string `json:"allowed_models"`
	Name          *string  `json:"name"`
	Enabled       *bool    `json:"enabled"`
	Key           *string  `json:"key"`
	Plan          []string `json:"plan" binding:"omitempty,dive,oneof=free plus team pro"`
	Route         []string `json:"route" binding:"omitempty,dive,oneof=web codex"`
}
