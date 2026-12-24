package handler

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

type TaskHandler struct{ service *service.TaskService }

func NewTaskHandler(service *service.TaskService) *TaskHandler { return &TaskHandler{service: service} }
func (h *TaskHandler) RegisterRoutes(router *gin.RouterGroup) {
	router.GET("/tasks", h.list)
	router.POST("/tasks/image-generation", h.imageGeneration)
	router.POST("/tasks/image-edit", h.imageEdit)
}

func (h *TaskHandler) list(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ids := []int64{}
	for _, value := range splitQuery(c.Query("ids")) {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			writeError(c, http.StatusBadRequest, errors.New("任务编号格式不正确"))
			return
		}
		ids = append(ids, id)
	}
	items, missing, err := h.service.List(c.Request.Context(), identity(c).ID, ids, splitQuery(c.Query("type")))
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, taskResponse(item))
	}
	writeResult(c, gin.H{"items": result, "missing_ids": missing}, err)
}
func (h *TaskHandler) imageGeneration(c *gin.Context) {
	call := h.service.StartImageLog(identity(c), c.Request.URL.Path, "image_generation")
	defer finishRejected(c, call)
	var body ImageGenerationRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请填写图片描述"))
		return
	}
	if body.Count == 0 {
		body.Count = 1
	}
	if body.Count < 1 || body.Count > 10 {
		writeError(c, http.StatusBadRequest, errors.New("n must be between 1 and 10"))
		return
	}
	if body.Quality == "" {
		body.Quality = "auto"
	}
	output, err := service.ParseImageOutput(body.OutputFormat, body.Background, body.OutputCompression)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	request := service.ImageRequest{Prompt: body.Prompt, Prompts: body.Prompts, Model: body.Model, Count: body.Count, Size: body.Size, Quality: body.Quality, ResponseFormat: "url", Options: output, AutoModel: body.Model == "" || body.Model == "auto", BaseURL: requestBaseURL(c)}
	if err := request.ValidatePrompts(); err != nil {
		writeImageInputError(c, err)
		return
	}
	request.Studio = body.Studio.turn(request)
	item, err := h.service.SubmitImage(c.Request.Context(), identity(c), request, body.HistoryID, body.TurnID, "image_generation", call)
	writeTask(c, item, err)
}
func (h *TaskHandler) imageEdit(c *gin.Context) {
	call := h.service.StartImageLog(identity(c), c.Request.URL.Path, "image_edit")
	defer finishRejected(c, call)
	request, err := parseImageRequest(c, h.service.ResolveModel)
	if err != nil {
		writeImageInputError(c, err)
		return
	}
	if len(request.Images) == 0 {
		writeError(c, http.StatusBadRequest, errors.New("image file or image_url is required"))
		return
	}
	if raw := c.PostForm("studio"); raw != "" {
		var studio studioImage
		if json.Unmarshal([]byte(raw), &studio) != nil {
			writeError(c, 400, errors.New("图片会话格式不正确"))
			return
		}
		request.Studio = studio.turn(request)
	}
	item, err := h.service.SubmitImage(c.Request.Context(), identity(c), request, request.HistoryID, request.TurnID, "image_edit", call)
	writeTask(c, item, err)
}
func writeTask(c *gin.Context, item repository.Task, err error) {
	if errors.Is(err, repository.ErrNotFound) || errors.Is(err, repository.ErrTurnConflict) {
		writeError(c, 409, repository.ErrTurnConflict)
		return
	}
	if errors.Is(err, service.ErrModelDenied) {
		writeError(c, 403, err)
		return
	}
	var limit *service.ImageError
	if errors.As(err, &limit) && limit.Status == 429 {
		writeImageError(c, err)
		return
	}
	if errors.Is(err, service.ErrTooManyTasks) {
		writeError(c, http.StatusTooManyRequests, err)
		return
	}
	writeResult(c, taskResponse(item), err)
}
func splitQuery(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}
func taskResponse(item repository.Task) gin.H {
	results := make([]gin.H, 0, len(item.Results))
	for _, result := range item.Results {
		results = append(results, gin.H{"position": result.Position, "type": result.Type, "name": result.Name, "url": result.URL, "revised_prompt": result.RevisedPrompt, "content_type": result.ContentType, "size": result.Size})
	}
	return gin.H{"id": item.ID, "title": item.Title, "history_id": item.HistoryID, "turn_id": item.TurnID, "type": item.Type, "status": item.Status, "prompt": item.Prompt, "prompt_deleted": item.PromptDeleted, "results_deleted": item.ResultsDeleted, "model": item.Model, "size": item.Size, "quality": item.Quality, "output_count": item.OutputCount, "error": item.Error, "progress": item.Progress, "duration_ms": item.DurationMS, "input_tokens": item.InputTokens, "output_tokens": item.OutputTokens, "total_tokens": item.TotalTokens, "created_at": item.CreatedAt, "updated_at": item.UpdatedAt, "started_at": item.StartedAt, "ended_at": item.EndedAt, "elapsed_seconds": item.ElapsedSeconds(), "results": results}
}

type ImageGenerationRequest struct {
	Studio    *studioImage `json:"studio"`
	Prompt    string       `json:"prompt"`
	Prompts   []string     `json:"prompts"`
	HistoryID *int64       `json:"history_id"`
	TurnID    *int64       `json:"turn_id"`
	Model     string       `json:"model"`
	Count     int          `json:"n"`
	Size      string       `json:"size"`
	Quality   string       `json:"quality"`
	// Optional output fields, same meaning as in /v1/images/generations.
	OutputFormat      string `json:"output_format"`
	Background        string `json:"background"`
	OutputCompression *int   `json:"output_compression"`
}

type studioImage struct {
	repository.StudioTurn
	Prompt     string         `json:"prompt"`
	Settings   map[string]any `json:"settings"`
	References []string       `json:"references"`
}

func (s *studioImage) turn(r service.ImageRequest) *repository.StudioTurn {
	if s == nil {
		return nil
	}
	if s.RetryIndex > 0 {
		return &s.StudioTurn
	}
	refs := make([]map[string]string, 0, len(r.Images))
	for i, data := range r.Images {
		url := ""
		if i < len(s.References) && strings.HasPrefix(s.References[i], "/assets/") {
			url = s.References[i]
		}
		if url == "" {
			url = "data:" + http.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
		refs = append(refs, map[string]string{"name": r.ImageNames[i], "url": url})
	}
	if s.Settings == nil {
		s.Settings = map[string]any{}
	}
	if s.Prompt == "" {
		s.Prompt = r.DisplayPrompt()
	}
	s.Settings["count"] = r.Count
	s.Question = s.Prompt
	s.Image = map[string]any{"model": r.Model, "prompt": s.Prompt, "settings": s.Settings, "references": refs}
	if len(r.Prompts) > 0 {
		s.Image["batch"] = map[string]any{"common": r.Prompt, "items": r.Prompts}
	}
	return &s.StudioTurn
}
