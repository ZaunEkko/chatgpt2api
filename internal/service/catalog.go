package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/upstream"
)

type ModelEntry struct {
	ID      string `json:"id"`
	Type    string `json:"type,omitempty"`
	Plan    string `json:"plan"`
	Route   string `json:"route"`
	Account int64  `json:"-"`
}

type CatalogService struct {
	accounts  *AccountService
	proxy     *ProxyService
	config    *config.Config
	mu        sync.Mutex
	expiresAt time.Time
	signature [32]byte
	entries   []ModelEntry
	partial   bool
	lookup    func(context.Context, repository.Account, string) ([]map[string]any, error)
}

func NewCatalogService(accounts *AccountService, proxy *ProxyService, cfg *config.Config) *CatalogService {
	s := &CatalogService{accounts: accounts, proxy: proxy, config: cfg}
	s.lookup = s.fetch
	return s
}

func (s *CatalogService) fetch(ctx context.Context, a repository.Account, route string) ([]map[string]any, error) {
	if route == "codex" {
		return upstream.NewCodexAPI(a.AccessToken, upstream.CodexBaseURL, a.Proxy, s.proxy).WithAccountID(a.AccountID).ListModels(ctx)
	}
	return upstream.NewOpenAIBackendAPI(a.AccessToken, a.Proxy, s.proxy, s.config).WithAccountID(a.AccountID).ListModels(ctx)
}

func validModel(id string) bool {
	return id != "" && id != "*" && id != "gpt-image-2.6" && id != "gpt-image-2.5" && !strings.Contains(id, "reserved_gate_") && !strings.ContainsAny(id, " \t\r\n")
}

// Only use model identifiers actually returned by the account. An unqualified
// family name is not evidence of any particular image variant.
func listedModels(rows []map[string]any) []string {
	result := []string{}
	for _, row := range rows {
		if row["is_hidden"] == true || row["hidden"] == true || row["visibility"] == "hide" || row["visibility"] == "hidden" || row["disabled"] == true || row["enabled"] == false {
			continue
		}
		id, _ := row["slug"].(string)
		if id == "" {
			id, _ = row["id"].(string)
		}
		if validModel(id) {
			result = append(result, id)
		}
		for _, field := range []string{"image_models", "image_generation_models", "supported_image_models", "variants"} {
			children, _ := row[field].([]any)
			for _, item := range children {
				switch v := item.(type) {
				case string:
					if strings.HasPrefix(v, "gpt-image-") && validModel(v) {
						result = append(result, v)
					}
				case map[string]any:
					for _, name := range listedModels([]map[string]any{v}) {
						if strings.HasPrefix(name, "gpt-image-") {
							result = append(result, name)
						}
					}
				}
			}
		}
	}
	return result
}

func (s *CatalogService) discover(ctx context.Context, a repository.Account) ([]ModelEntry, bool) {
	var entries []ModelEntry
	add := func(id, kind, route string) {
		entries = append(entries, ModelEntry{ID: id, Type: kind, Route: route, Plan: a.Type, Account: a.ID})
	}
	// These are service endpoints backed by an authenticated session, not
	// selectable chat models in the remote model list.
	add("gpt-tts", "audio", "web")
	add("gpt-transcribe", "audio", "web")
	imageQuota := a.Status == "正常" && a.Quota > 0
	if a.Email == nil {
		return entries, true
	}
	token, err := s.accounts.refreshToken(ctx, a, false)
	if err != nil || token == "" {
		return entries, true
	}
	a.AccessToken = token
	partial := false
	for _, route := range []string{"web", "codex"} {
		if route == "codex" && (!a.IsCodex || !slices.Contains(paidPlans, a.Type)) {
			continue
		}
		rows, err := s.lookup(ctx, a, route)
		if err != nil {
			partial = true
			continue
		}
		ids := listedModels(rows)
		if route == "codex" {
			controller := slices.ContainsFunc(ids, func(id string) bool {
				return !strings.HasPrefix(id, "gpt-image-") && id != "auto" && id != "gpt-tts" && id != "gpt-transcribe"
			})
			if !controller {
				continue
			}
		}
		// A route offering generation but no tool IDs keeps its existing
		// default transport alias. Never infer a named 2.5 or 2.6 variant.
		if imageQuota && !slices.ContainsFunc(ids, IsImageModel) {
			add("gpt-image-2", "image", route)
		}
		for _, name := range ids {
			if name == "gpt-tts" || name == "gpt-transcribe" {
				continue
			}
			if strings.HasPrefix(name, "gpt-image-") {
				if imageQuota {
					add(name, "image", route)
				}
			} else if route == "codex" {
				if name != "auto" {
					add(name, "controller", route)
				}
			} else {
				add(name, "", route)
			}
		}
	}
	return entries, partial
}

// Check live pool membership even on cache hits. Key by account, credential,
// route and availability, so replacing an account never inherits its catalog.
func (s *CatalogService) Snapshot(ctx context.Context, refresh bool) ([]ModelEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.accounts.repo.ActiveAccounts(ctx)
	if err != nil {
		return nil, false, err
	}
	h := sha256.New()
	for _, a := range accounts {
		fmt.Fprintf(h, "%d/%s/%s/%t/%t/%s/%s/%s\n", a.ID, a.Type, a.Status, a.IsCodex, a.Quota > 0, a.AccountID, a.AccessToken, a.Proxy)
	}
	var signature [32]byte
	copy(signature[:], h.Sum(nil))
	if signature != s.signature || time.Now().After(s.expiresAt) || refresh {
		deadline, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var group sync.WaitGroup
		sem := make(chan struct{}, 6)
		rows := make([][]ModelEntry, len(accounts))
		failed := make([]bool, len(accounts))
		for i, a := range accounts {
			if a.AccessToken == "" || a.Email == nil {
				continue
			}
			group.Go(func() {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-deadline.Done():
					failed[i] = true
					return
				}
				rows[i], failed[i] = s.discover(deadline, a)
			})
		}
		group.Wait()
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		s.entries = nil
		for _, items := range rows {
			s.entries = append(s.entries, items...)
		}
		s.partial = slices.Contains(failed, true)
		s.signature = signature
		s.expiresAt = time.Now().Add(30 * time.Second)
	}
	visible := make([]ModelEntry, 0, len(s.entries))
	for _, e := range s.entries {
		if !slices.Contains(s.config.DisabledModels, e.ID) {
			visible = append(visible, e)
		}
	}
	return visible, s.partial, nil
}

func (s *CatalogService) textAccounts(ctx context.Context, id Identity, model string) ([]int64, error) {
	entries, _, err := s.Snapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, e := range entries {
		if e.Type == "" && e.ID == model && id.allowsEntry(e) {
			ids = append(ids, e.Account)
		}
	}
	if len(ids) == 0 {
		return nil, ErrModelDenied
	}
	return ids, nil
}

func (s *CatalogService) imageAccounts(ctx context.Context, id Identity, model string) (map[int64]string, error) {
	entries, _, err := s.Snapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	name, plan, route := imageAlias(model)
	eligible := map[int64]string{}
	controllers := map[int64]string{}
	for _, e := range entries {
		if e.Type == "controller" && (controllers[e.Account] == "" || e.ID == s.config.Image.CodexModel) {
			controllers[e.Account] = e.ID
		}
	}
	for _, e := range entries {
		if e.Type != "image" || e.Route != route || e.ID != name || (plan != "" && plan != e.Plan) || !id.allowsEntry(e) {
			continue
		}
		if route == "codex" && controllers[e.Account] == "" {
			continue
		}
		eligible[e.Account] = controllers[e.Account]
	}
	if len(eligible) == 0 {
		return nil, ErrModelDenied
	}
	return eligible, nil
}
