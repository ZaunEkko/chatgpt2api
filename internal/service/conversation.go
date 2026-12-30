package service

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

type ConversationService struct {
	repo    *repository.Repository
	images  *ImageService
	started int64
	// Held for reading while a request stores its reference images and links
	// them to a record, and for writing while an unused one is removed.
	references sync.RWMutex
}

// The streaming response may be disconnected by a page reload. Persist the
// final state with a separate, bounded context even when the request is gone.
func (s *ConversationService) BeginChat(ctx context.Context, owner, model string, t repository.StudioTurn) (int64, func(string, bool) error, error) {
	token := NewID("chat_")
	id, err := s.repo.BeginChat(ctx, owner, model, token, t)
	if err != nil {
		return 0, nil, err
	}
	return id, func(text string, interrupted bool) error {
		if strings.TrimSpace(text) == "" {
			text = "请求未完成：回复已中断，请重新发送。"
			interrupted = true
		}
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		return persistTask(func() error { return s.repo.FinishChat(save, owner, id, token, text, interrupted) })
	}, nil
}

func NewConversationService(repo *repository.Repository, images *ImageService) *ConversationService {
	return &ConversationService{repo: repo, images: images, started: time.Now().UnixMilli()}
}

func (s *ConversationService) RememberChat(ctx context.Context, owner, model string) {
	s.repo.RememberModel(ctx, owner, "chat", model)
}
func (s *ConversationService) List(ctx context.Context, ownerID string, conversationType string) ([]repository.Conversation, error) {
	return s.repo.Conversations(ctx, ownerID, conversationType)
}
func (s *ConversationService) Get(ctx context.Context, ownerID string, id int64) (repository.Conversation, error) {
	row, err := s.repo.Conversation(ctx, ownerID, id)
	// A stream cannot outlive the serving process. Old pending placeholders
	// must not keep a reopened conversation in a polling loop after a restart.
	messages, _ := row.Messages.([]any)
	for _, raw := range messages {
		m, _ := raw.(map[string]any)
		since, _ := m["pending_since"].(float64)
		if m["pending_chat"] != nil && int64(since) < s.started {
			delete(m, "pending_chat")
			delete(m, "pending_since")
			m["content"], m["interrupted"] = "请求未完成：服务已重启，请重新发送。", true
		}
	}
	return row, err
}
func (s *ConversationService) Create(ctx context.Context, item repository.Conversation) (repository.Conversation, error) {
	if item.Messages == nil {
		item.Messages = []map[string]any{}
	}
	if item.Extra == nil {
		item.Extra = map[string]any{}
	}
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	return s.repo.SaveConversation(ctx, item)
}

func (s *ConversationService) Update(ctx context.Context, ownerID string, id int64, patch ConversationPatch) (repository.Conversation, error) {
	item, err := s.repo.Conversation(ctx, ownerID, id)
	if err != nil {
		return repository.Conversation{}, err
	}
	if patch.Title != nil {
		item.Title = *patch.Title
	}
	if patch.Type != nil {
		item.Type = *patch.Type
	}
	if patch.Model != nil {
		item.Model = *patch.Model
	}
	if patch.Messages != nil {
		item.Messages = patch.Messages
	}
	if patch.Extra != nil {
		item.Extra = patch.Extra
	}
	item.UpdatedAt = time.Now().UTC()
	return s.repo.SaveConversation(ctx, item)
}

func (s *ConversationService) Delete(ctx context.Context, ownerID string, id int64) (bool, error) {
	item, err := s.repo.Conversation(ctx, ownerID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	removed, err := s.repo.DeleteConversation(ctx, ownerID, id)
	if err != nil || !removed {
		return removed, err
	}
	var files []repository.File
	for _, asset := range referencedAssets(item.Messages) {
		if file, err := s.repo.Asset(ctx, asset); err == nil {
			files = append(files, file)
		}
	}
	s.dropReferences(ctx, ownerID, files)
	return true, nil
}
func (s *ConversationService) Clear(ctx context.Context, ownerID string, conversationType string) (int64, error) {
	removed, err := s.repo.DeleteConversations(ctx, ownerID, conversationType)
	if err != nil || removed == 0 {
		return removed, err
	}
	files, err := s.repo.OwnedFiles(ctx, ownerID, referenceKind)
	if err != nil {
		log.Printf("could not list reference images: %T", err)
	}
	s.dropReferences(ctx, ownerID, files)
	return removed, nil
}

type ConversationPatch struct {
	Title    *string
	Type     *string
	Model    *string
	Messages any
	Extra    map[string]any
}

// Store one turn per external request, even for n>1. Persist only owner-
// authenticated asset references: signed links expire. Uploaded images are kept
// as files of the same owner, so the record shows what was edited, and are
// removed with the last record that uses them.
func (s *ConversationService) RecordAPIImages(ctx context.Context, ownerID string, req ImageRequest, results []ImageResult, failure error) error {
	settings := map[string]any{"ratio": "auto", "count": req.Count, "quality": req.Quality}
	w, h, _ := strings.Cut(strings.ToLower(req.Size), "x")
	width, _ := strconv.Atoi(w)
	height, _ := strconv.Atoi(h)
	if width > 0 && height > 0 {
		settings["width"], settings["height"], settings["ratio"] = width, height, "custom"
	}
	kind := "API 生图"
	if len(req.Images) > 0 {
		kind = "API 改图"
	}
	prompt := req.DisplayPrompt()
	s.references.RLock()
	defer s.references.RUnlock()
	turn := map[string]any{"model": req.Model, "prompt": prompt, "settings": settings, "references": s.saveReferences(ctx, ownerID, req), "source": kind}
	if req.Prompts != nil {
		turn["batch"] = map[string]any{"common": req.Prompt, "items": req.Prompts}
	}
	parts := make([]map[string]any, req.Count)
	for index := range parts {
		parts[index] = map[string]any{"type": "image_task", "status": "error", "index": index + 1, "error": "第 " + strconv.Itoa(index+1) + " 张生成失败"}
	}
	for _, result := range results {
		if result.Index >= 0 && result.Index < len(parts) {
			parts[result.Index] = map[string]any{"type": "image_url", "index": result.Index + 1, "image_url": map[string]string{"url": "/assets/" + result.AssetID}}
		}
	}
	reply := map[string]any{"role": "assistant", "content": parts, "image_turn": turn}
	if failure != nil {
		reply["content"] = "图片请求未完成，请检查调用结果后重试。"
	}
	save, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.Create(save, repository.Conversation{OwnerID: ownerID, Title: kind + " · " + title(prompt), Type: "image", Model: req.Model,
		Messages: []map[string]any{{"role": "user", "content": prompt}, reply},
		Extra:    map[string]any{"source": "api", "image_settings": settings},
	})
	return err
}

// saveReferences keeps the uploaded images of an API edit. The generation is
// already paid for, so a slow or failing store only leaves an image out.
func (s *ConversationService) saveReferences(ctx context.Context, ownerID string, req ImageRequest) []any {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ids := make([]string, len(req.Images))
	var wait sync.WaitGroup
	for index, data := range req.Images {
		wait.Add(1)
		go func() {
			defer wait.Done()
			id, err := s.images.SaveReference(ctx, data, ownerID)
			if err != nil {
				log.Printf("could not save an API reference image: %T", err)
				return
			}
			ids[index] = id
		}()
	}
	wait.Wait()
	references := []any{}
	for index, id := range ids {
		if id == "" {
			continue
		}
		name := ""
		if index < len(req.ImageNames) {
			name = req.ImageNames[index]
		}
		if name == "" {
			name = "image.png"
		}
		references = append(references, map[string]any{"name": name, "url": "/assets/" + id})
	}
	return references
}
