package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

type ConversationHandler struct{ service *service.ConversationService }

var conversationTypes = map[string]bool{"chat": true, "image": true, "speech": true, "transcription": true}

func NewConversationHandler(service *service.ConversationService) *ConversationHandler {
	return &ConversationHandler{service: service}
}

func (h *ConversationHandler) RegisterRoutes(router *gin.RouterGroup) {
	router.GET("/conversations", h.list)
	router.POST("/conversations", h.create)
	router.DELETE("/conversations", h.clear)
	router.GET("/conversations/:id", h.get)
	router.PATCH("/conversations/:id", h.update)
	router.DELETE("/conversations/:id", h.delete)
	router.POST("/conversations/move", h.move)
	router.GET("/conversation-folders", h.folders)
	router.POST("/conversation-folders", h.saveFolder)
	router.PATCH("/conversation-folders/:id", h.saveFolder)
	router.DELETE("/conversation-folders/:id", h.deleteFolder)
}

func (h *ConversationHandler) list(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if query := c.Query("q"); query != "" {
		h.search(c, query)
		return
	}
	conversationType := c.Query("type")
	if conversationType != "" && !conversationTypes[conversationType] {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话类型不正确"))
		return
	}
	items, err := h.service.List(c.Request.Context(), identity(c).ID, conversationType)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, conversationRow(item))
	}
	c.JSON(http.StatusOK, result)
}

func conversationRow(item repository.Conversation) gin.H {
	return gin.H{"id": item.ID, "title": item.Title, "type": item.Type, "folder_id": item.FolderID, "updated_at": item.UpdatedAt}
}

func (h *ConversationHandler) search(c *gin.Context, query string) {
	hits, err := h.service.Search(c.Request.Context(), identity(c).ID, query)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	result := make([]gin.H, 0, len(hits))
	for _, hit := range hits {
		row := conversationRow(hit.Conversation)
		row["snippet"] = hit.Snippet
		result = append(result, row)
	}
	c.JSON(http.StatusOK, result)
}

func (h *ConversationHandler) move(c *gin.Context) {
	var body struct {
		IDs      []int64 `json:"ids" binding:"min=1,max=20000"`
		FolderID int64   `json:"folder_id" binding:"min=0"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusUnprocessableEntity, errors.New("请选择要移动的记录"))
		return
	}
	moved, err := h.service.Move(c.Request.Context(), identity(c).ID, body.IDs, body.FolderID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("这个文件夹不存在"))
		return
	}
	writeResult(c, gin.H{"moved": moved}, err)
}

func folderRow(item repository.Folder) gin.H { return gin.H{"id": item.ID, "name": item.Name} }

func (h *ConversationHandler) folders(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	items, err := h.service.Folders(c.Request.Context(), identity(c).ID)
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, folderRow(item))
	}
	writeResult(c, result, err)
}

// saveFolder creates a folder, or renames the one named in the path.
func (h *ConversationHandler) saveFolder(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = conversationID(c); !ok {
			return
		}
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusUnprocessableEntity, service.ErrFolderName)
		return
	}
	item, err := h.service.SaveFolder(c.Request.Context(), identity(c).ID, id, body.Name)
	switch {
	case errors.Is(err, service.ErrFolderName):
		writeError(c, http.StatusUnprocessableEntity, err)
	case errors.Is(err, repository.ErrFolderExists):
		writeError(c, http.StatusConflict, err)
	case errors.Is(err, repository.ErrNotFound):
		writeError(c, http.StatusNotFound, errors.New("这个文件夹不存在"))
	default:
		writeResult(c, folderRow(item), err)
	}
}

func (h *ConversationHandler) deleteFolder(c *gin.Context) {
	id, ok := conversationID(c)
	if !ok {
		return
	}
	err := h.service.DeleteFolder(c.Request.Context(), identity(c).ID, id)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("这个文件夹不存在"))
		return
	}
	writeResult(c, gin.H{"ok": true}, err)
}

func (h *ConversationHandler) create(c *gin.Context) {
	var body CreateConversationRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话内容格式不正确"))
		return
	}
	if body.Title == nil || body.Type == nil || body.Model == nil || !conversationTypes[*body.Type] {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话内容格式不正确"))
		return
	}
	item, err := h.service.Create(c.Request.Context(), repository.Conversation{OwnerID: identity(c).ID, Title: *body.Title, Type: *body.Type, Model: *body.Model, Messages: body.Messages, Extra: body.Extra})
	writeResult(c, toConversationResponse(item), err)
}

func (h *ConversationHandler) get(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	id, ok := conversationID(c)
	if !ok {
		return
	}
	item, err := h.service.Get(c.Request.Context(), identity(c).ID, id)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("这条对话不存在"))
		return
	}
	writeResult(c, toConversationResponse(item), err)
}

func (h *ConversationHandler) update(c *gin.Context) {
	var body UpdateConversationRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话内容格式不正确"))
		return
	}
	if body.Type != nil && !conversationTypes[*body.Type] {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话类型不正确"))
		return
	}
	id, ok := conversationID(c)
	if !ok {
		return
	}
	item, err := h.service.Update(c.Request.Context(), identity(c).ID, id, service.ConversationPatch{Title: body.Title, Type: body.Type, Model: body.Model, Messages: body.Messages, Extra: body.Extra})
	if errors.Is(err, repository.ErrNotFound) {
		writeError(c, http.StatusNotFound, errors.New("conversation not found"))
		return
	}
	writeResult(c, toConversationResponse(item), err)
}

func (h *ConversationHandler) delete(c *gin.Context) {
	id, ok := conversationID(c)
	if !ok {
		return
	}
	removed, err := h.service.Delete(c.Request.Context(), identity(c).ID, id)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if !removed {
		writeError(c, http.StatusNotFound, errors.New("conversation not found"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ConversationHandler) clear(c *gin.Context) {
	conversationType := c.Query("type")
	if conversationType != "" && !conversationTypes[conversationType] {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话类型不正确"))
		return
	}
	removed, err := h.service.Clear(c.Request.Context(), identity(c).ID, conversationType)
	writeResult(c, gin.H{"removed": removed}, err)
}
func conversationID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusUnprocessableEntity, errors.New("对话编号格式不正确"))
		return 0, false
	}
	return id, true
}
func toConversationResponse(item repository.Conversation) ConversationResponse {
	return ConversationResponse{ID: item.ID, Title: item.Title, Type: item.Type, Model: item.Model, Messages: item.Messages, Extra: item.Extra, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

type ConversationResponse struct {
	ID        int64          `json:"id"`
	Title     string         `json:"title"`
	Type      string         `json:"type"`
	Model     string         `json:"model"`
	Messages  any            `json:"messages"`
	Extra     map[string]any `json:"extra"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}
type CreateConversationRequest struct {
	Title    *string          `json:"title"`
	Type     *string          `json:"type"`
	Model    *string          `json:"model"`
	Messages []map[string]any `json:"messages"`
	Extra    map[string]any   `json:"extra"`
}
type UpdateConversationRequest struct {
	Title    *string        `json:"title"`
	Type     *string        `json:"type"`
	Model    *string        `json:"model"`
	Messages any            `json:"messages"`
	Extra    map[string]any `json:"extra"`
}
