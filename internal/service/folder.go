package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

var ErrFolderName = errors.New("文件夹名称须为 1–40 个字")

func (s *ConversationService) Folders(ctx context.Context, ownerID string) ([]repository.Folder, error) {
	return s.repo.Folders(ctx, ownerID)
}

func (s *ConversationService) SaveFolder(ctx context.Context, ownerID string, id int64, name string) (repository.Folder, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return repository.Folder{}, ErrFolderName
	}
	return s.repo.SaveFolder(ctx, ownerID, id, name)
}

func (s *ConversationService) DeleteFolder(ctx context.Context, ownerID string, id int64) error {
	return s.repo.DeleteFolder(ctx, ownerID, id)
}

func (s *ConversationService) Move(ctx context.Context, ownerID string, ids []int64, folderID int64) (int64, error) {
	return s.repo.MoveConversations(ctx, ownerID, ids, folderID)
}

// SearchHit is a conversation with the text around its first match.
type SearchHit struct {
	repository.Conversation
	Snippet string
}

// Search finds conversations that contain every word of the query in their
// title, messages or image descriptions.
func (s *ConversationService) Search(ctx context.Context, ownerID, query string) ([]SearchHit, error) {
	if runes := []rune(query); len(runes) > 200 {
		query = string(runes[:200])
	}
	terms := strings.Fields(strings.ToLower(query))
	hits := []SearchHit{}
	if len(terms) == 0 {
		return hits, nil
	}
	err := s.repo.SearchConversations(ctx, ownerID, terms, func(item repository.Conversation) {
		body := conversationText(item.Messages)
		all := strings.ToLower(item.Title + "\n" + body)
		for _, term := range terms {
			if !strings.Contains(all, term) {
				return
			}
		}
		item.Messages = nil
		hits = append(hits, SearchHit{Conversation: item, Snippet: snippet(body, terms)})
	})
	return hits, err
}

// conversationText collects what a person can read in a conversation. Encoded
// images, links and settings are left out so they cannot match a search.
func conversationText(messages any) string {
	var lines []string
	add := func(value any) {
		if text, _ := value.(string); strings.TrimSpace(text) != "" {
			lines = append(lines, text)
		}
	}
	items, _ := messages.([]any)
	for _, raw := range items {
		message, _ := raw.(map[string]any)
		add(message["content"])
		parts, _ := message["content"].([]any)
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			add(part["text"])
			add(part["name"])
		}
		turn, _ := message["image_turn"].(map[string]any)
		batch, _ := turn["batch"].(map[string]any)
		add(turn["prompt"])
		add(batch["common"])
		prompts, _ := batch["items"].([]any)
		for _, prompt := range prompts {
			add(prompt)
		}
	}
	return strings.Join(lines, "\n")
}

func snippet(text string, terms []string) string {
	lower := strings.ToLower(text)
	for _, term := range terms {
		at := strings.Index(lower, term)
		if at < 0 {
			continue
		}
		// Lowercasing can change byte lengths but never the number of runes.
		runes := []rune(text)
		hit := utf8.RuneCountInString(lower[:at])
		start, end := max(0, hit-10), min(len(runes), hit+50)
		cut := strings.Join(strings.Fields(string(runes[start:end])), " ")
		if start > 0 {
			cut = "…" + cut
		}
		return cut
	}
	return ""
}

// referencedAssets lists the reference images a conversation links to.
func referencedAssets(messages any) []string {
	var ids []string
	items, _ := messages.([]any)
	for _, raw := range items {
		message, _ := raw.(map[string]any)
		turn, _ := message["image_turn"].(map[string]any)
		references, _ := turn["references"].([]any)
		for _, raw := range references {
			reference, _ := raw.(map[string]any)
			url, _ := reference["url"].(string)
			if id, ok := strings.CutPrefix(url, "/assets/"); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// dropReferences deletes uploaded references that no remaining conversation
// uses. Generated images are never touched. The record is already gone, so a
// failure here only leaves a file for retention to collect.
func (s *ConversationService) dropReferences(ctx context.Context, ownerID string, files []repository.File) {
	ctx = context.WithoutCancel(ctx)
	for _, file := range files {
		if file.Kind != referenceKind || file.OwnerID != ownerID {
			continue
		}
		func() {
			// A request may be about to link the same image to a new record.
			s.references.Lock()
			defer s.references.Unlock()
			used, err := s.repo.ConversationsMention(ctx, ownerID, file.AssetID)
			if err == nil && !used {
				_, err = s.images.Delete(ctx, file.Path)
			}
			if err != nil {
				log.Printf("could not remove an unused reference image: %T", err)
			}
		}()
	}
}
