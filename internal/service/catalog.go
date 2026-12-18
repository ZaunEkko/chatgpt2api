package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/upstream"
)

type ModelEntry struct {
	ID        string `json:"id"`
	Type      string `json:"type,omitempty"`
	Plan      string `json:"plan"`
	Route     string `json:"route"`
	Account   int64  `json:"-"`
	RequestID string `json:"-"`
	PublicID  string `json:"public_id,omitempty"`
	Preset    bool   `json:"preset,omitempty"`
}

type CatalogService struct {
	accounts   *AccountService
	proxy      *ProxyService
	config     *config.Config
	mu         sync.Mutex
	refreshing chan struct{}
	expiresAt  time.Time
	signature  [32]byte
	entries    []ModelEntry
	partial    bool
	lookup     func(context.Context, repository.Account, string) ([]map[string]any, error)
}

func NewCatalogService(accounts *AccountService, proxy *ProxyService, cfg *config.Config) *CatalogService {
	s := &CatalogService{accounts: accounts, proxy: proxy, config: cfg}
	s.lookup = s.fetch
	return s
}

func (s *CatalogService) RecentModels(ctx context.Context, viewer Identity) map[string]string {
	models, err := s.accounts.repo.RecentModels(ctx, viewer.ID)
	if err != nil {
		log.Printf("read studio preferences: %T", err)
	}
	return models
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

// Web publishes both selectors (instant, thinking, fallback, etc.) and
// concrete models. Keep the transport slug private to each account.
var namedWebModel = regexp.MustCompile(`^gpt-[0-9]+(\.[0-9]+)?-[a-z][a-z0-9]*-wm$`)
var webVersion = regexp.MustCompile(`^gpt-([0-9]+)-([0-9]+)(-mini|-instant|-thinking)?$`)
var webSelector = regexp.MustCompile(`^gpt-[0-9]+(-[0-9]+)?(-(instant|thinking|mini|t-mini(-mini)?))?(-wm)?$`)

func publicTextID(name string) string {
	if matches := webVersion.FindStringSubmatch(name); matches != nil {
		return "gpt-" + matches[1] + "." + matches[2] + matches[3]
	}
	if namedWebModel.MatchString(name) && !webSelector.MatchString(name) {
		return strings.TrimSuffix(name, "-wm")
	}
	return name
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
		// Chat catalogs often omit the entire Images API. Give eligible
		// accounts explicit presets only in that case. A real list wins.
		if imageQuota && !slices.ContainsFunc(ids, IsImageModel) {
			presets := []string{"gpt-image-2"}
			if route == "codex" && (a.Type == "plus" || a.Type == "pro") {
				presets = append(presets, upstream.NativeImageVariants()...)
			}
			for _, name := range presets {
				add(name, "image", route)
				entries[len(entries)-1].Preset = true
			}
		}
		paid := slices.Contains(paidPlans, a.Type)
		named := paid && slices.ContainsFunc(ids, func(name string) bool { return strings.HasSuffix(name, "-wm") && publicTextID(name) != name })
		for _, name := range ids {
			if name == "gpt-tts" || name == "gpt-transcribe" {
				continue
			}
			if strings.HasPrefix(name, "gpt-image-") {
				if imageQuota && (!upstream.IsNativeImageVariant(name) || route == "codex") {
					add(name, "image", route)
				}
			} else if route == "codex" {
				if name != "auto" {
					add(name, "controller", route)
				}
			} else {
				// Free accounts can list paid work-mode selectors even when sending
				// a turn requires an upgrade. Keep their normal chat models.
				if !paid && strings.HasSuffix(name, "-wm") {
					continue
				}
				if name == "research" || name == "gpt-instant-fallback" || strings.Contains(name, "-t-mini") || (named && webSelector.MatchString(name)) {
					continue
				}
				add(publicTextID(name), "", route)
				entries[len(entries)-1].RequestID = name
			}
		}
	}
	return entries, partial
}

// ProbeText reads the Web catalog at grant-edit time, once per selected
// plan. Failed accounts may be replaced only by peers of the same plan.
// The per-account routing table still governs actual requests.
func (s *CatalogService) ProbeText(ctx context.Context, plans []string) ([]ModelEntry, bool, error) {
	accounts, err := s.accounts.repo.ActiveAccounts(ctx)
	if err != nil {
		return nil, false, err
	}
	groups := map[string][]repository.Account{}
	for _, a := range accounts {
		if a.Email != nil && a.AccessToken != "" && slices.Contains(plans, a.Type) {
			groups[a.Type] = append(groups[a.Type], a)
		}
	}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var rows []ModelEntry
	partial := false
	for _, group := range groups {
		wg.Go(func() {
			for _, a := range group {
				if deadline.Err() != nil {
					break
				}
				attempt, stop := context.WithTimeout(deadline, 4*time.Second)
				a.IsCodex = false // this is only a probe of Web text models
				found, failed := s.discover(attempt, a)
				stop()
				if failed {
					continue
				}
				text := slices.DeleteFunc(found, func(e ModelEntry) bool { return e.Type != "" })
				if len(text) == 0 {
					continue
				}
				mu.Lock()
				rows = append(rows, text...)
				mu.Unlock()
				// Expose changes to this account immediately. Do not copy its
				// capabilities to the other accounts sharing the plan.
				s.mu.Lock()
				if s.entries != nil {
					updated := slices.DeleteFunc(slices.Clone(s.entries), func(e ModelEntry) bool { return e.Account == a.ID && e.Type == "" })
					s.entries = append(updated, text...)
				}
				s.mu.Unlock()
				return
			}
			mu.Lock()
			partial = true
			mu.Unlock()
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	return s.filtered(rows, partial)
}

// Check live pool membership even on cache hits. Key by account, credential,
// route and availability, so replacing an account never inherits its catalog.
func (s *CatalogService) Snapshot(ctx context.Context, refresh bool) ([]ModelEntry, bool, error) {
	for {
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

		s.mu.Lock()
		same := signature == s.signature
		now := time.Now()
		if same && !refresh && now.Before(s.expiresAt.Add(10*time.Minute)) {
			entries, partial := s.entries, s.partial
			if !now.Before(s.expiresAt) && s.refreshing == nil {
				s.refreshing = make(chan struct{})
				// The response can finish before the shared, time-bounded lookup.
				go s.refresh(context.WithoutCancel(ctx), accounts, signature)
			}
			s.mu.Unlock()
			return s.filtered(entries, partial)
		}
		if done := s.refreshing; done != nil {
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-done:
				refresh = false
				continue
			}
		}
		s.refreshing = make(chan struct{})
		s.mu.Unlock()
		return s.refresh(ctx, accounts, signature)
	}
}

func (s *CatalogService) refresh(ctx context.Context, accounts []repository.Account, signature [32]byte) ([]ModelEntry, bool, error) {
	entries, partial := s.collect(ctx, accounts)
	s.mu.Lock()
	err := ctx.Err()
	if err == nil {
		s.entries, s.partial, s.signature = entries, partial, signature
		s.expiresAt = time.Now().Add(30 * time.Second)
	}
	close(s.refreshing)
	s.refreshing = nil
	s.mu.Unlock()
	if err != nil {
		return nil, false, err
	}
	return s.filtered(entries, partial)
}

// The network round trip runs outside the cache lock. Readers may reuse
// the previous snapshot only if account membership and availability match.
func (s *CatalogService) collect(ctx context.Context, accounts []repository.Account) ([]ModelEntry, bool) {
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

	var entries []ModelEntry
	for _, items := range rows {
		entries = append(entries, items...)
	}
	return entries, slices.Contains(failed, true)
}

func (s *CatalogService) filtered(entries []ModelEntry, partial bool) ([]ModelEntry, bool, error) {
	visible := make([]ModelEntry, 0, len(entries))
	for _, e := range entries {
		if !slices.Contains(s.config.DisabledModels, e.ID) && (e.RequestID == "" || !slices.Contains(s.config.DisabledModels, e.RequestID)) {
			visible = append(visible, e)
		}
	}
	return visible, partial, nil
}

func (s *CatalogService) textAccounts(ctx context.Context, id Identity, model string) (map[int64]string, error) {
	entries, _, err := s.Snapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	ids := map[int64]string{}
	for _, e := range entries {
		if e.Type == "" && e.ID == publicTextID(model) && id.allowsEntry(e) {
			if ids[e.Account] == "" || e.RequestID == model {
				ids[e.Account] = e.RequestID
			}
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
		if route == "web" {
			eligible[e.Account] = "auto"
		} else {
			eligible[e.Account] = controllers[e.Account]
		}
	}
	if route == "web" {
		for _, e := range entries {
			if _, ok := eligible[e.Account]; ok && e.Type == "" && e.ID == publicTextID(s.config.DefaultModel) {
				eligible[e.Account] = e.RequestID
			}
		}
	}
	if len(eligible) == 0 {
		return nil, ErrModelDenied
	}
	return eligible, nil
}
