package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/ZaunEkko/chatgpt2api/internal/upstream"
)

var ErrModelDenied = errors.New("未获授权使用这个模型或线路")
var paidPlans = []string{"plus", "team", "pro"}

func NormalizeGrants(models []string) ([]string, error) {
	if models == nil {
		return nil, nil
	}
	result := make([]string, 0, len(models))
	for _, model := range models {
		model = strings.TrimSpace(model)
		if !validModel(CanonicalModel(model)) || model == "auto" {
			return nil, ErrModelDenied
		}
		result = append(result, CanonicalModel(model))
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}

func imageAlias(model string) (name, plan, route string) {
	name = model
	for _, p := range paidPlans {
		if strings.HasPrefix(name, p+"-") {
			plan = p
			name = strings.TrimPrefix(name, p+"-")
			break
		}
	}
	if strings.HasPrefix(name, "codex-gpt-image-") {
		return strings.TrimPrefix(name, "codex-"), plan, "codex"
	}
	if strings.HasPrefix(name, "gpt-image-") {
		if plan != "" || upstream.IsNativeImageVariant(name) {
			return name, plan, "codex"
		}
		return name, "", "web"
	}
	return publicTextID(model), "", ""
}

func CanonicalModel(model string) string {
	name, _, _ := imageAlias(model)
	return name
}
func ImageRoute(model string) string {
	_, _, route := imageAlias(model)
	return route
}

func IsImageModel(model string) bool {
	name, _, route := imageAlias(model)
	return route != "" && validModel(name)
}

// APIModelScope classifies a model consistently for external grants and listings.
func APIModelScope(model string) string {
	switch {
	case IsImageModel(model):
		return "image"
	case model == "gpt-tts" || model == "gpt-transcribe":
		return "audio"
	case model != "auto" && validModel(model):
		return "chat"
	default:
		return ""
	}
}

func (id Identity) HasChatGrant() bool {
	return slices.ContainsFunc(id.AllowedModels, func(model string) bool {
		return APIModelScope(model) == "chat"
	})
}

func (id Identity) Permits(model string) bool {
	if id.Role == "admin" {
		return true
	}
	name, plan, route := imageAlias(model)
	if !id.granted(name) {
		return false
	}
	if plan != "" && !slices.Contains(id.Plans, plan) {
		return false
	}
	if route != "" && !slices.Contains(id.Routes, route) {
		return false
	}
	if route == "codex" {
		return slices.ContainsFunc(id.Plans, func(p string) bool { return slices.Contains(paidPlans, p) })
	}
	return true
}

func (id Identity) PlanFilter() map[string]bool {
	if len(id.Plans) == 0 {
		return nil
	}
	result := map[string]bool{}
	for _, p := range id.Plans {
		result[p] = true
	}
	return result
}

// An explicit image alias can only narrow the key's plan and route.
func (id Identity) ImageScope(model string) (routes, plans []string) {
	_, plan, route := imageAlias(model)
	routes, plans = id.Routes, id.Plans
	if route != "" {
		routes = []string{route}
	}
	if plan != "" {
		plans = []string{plan}
	}
	if !slices.Contains(routes, "web") {
		plans = slices.Clone(plans)
		if len(plans) == 0 {
			plans = slices.Clone(paidPlans)
		}
		plans = slices.DeleteFunc(plans, func(p string) bool { return !slices.Contains(paidPlans, p) })
		if len(plans) == 0 {
			plans = []string{"unavailable"}
		}
	}
	return
}

func (id Identity) granted(name string) bool {
	return slices.ContainsFunc(id.AllowedModels, func(grant string) bool { return publicTextID(grant) == name })
}

func (id Identity) allowsEntry(e ModelEntry) bool {
	return id.Role == "admin" || (slices.Contains(id.Plans, e.Plan) && id.granted(e.ID) && (e.Type != "image" || slices.Contains(id.Routes, e.Route)))
}

func (s *CatalogService) Visible(ctx context.Context, id Identity, refresh bool) ([]string, error) {
	if id.Role != "admin" && len(id.AllowedModels) == 0 {
		return []string{}, nil
	}
	entries, _, err := s.Snapshot(ctx, refresh && id.Role == "admin")
	if err != nil {
		return nil, err
	}
	result := []string{}
	for _, e := range entries {
		if !id.allowsEntry(e) || e.Type == "controller" {
			continue
		}
		result = append(result, PublicImageID(e))
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}

// PublicImageID disambiguates shared IDs without changing non-image entries.
func PublicImageID(e ModelEntry) string {
	if e.Type != "image" || e.Route != "codex" || upstream.IsNativeImageVariant(e.ID) {
		return e.ID
	}
	if e.ID == "gpt-image-2" {
		return "codex-" + e.ID
	}
	return e.Plan + "-" + e.ID
}

// Preferred returns a public ID, never a model outside the key's catalog.
func (s *CatalogService) Preferred(id Identity, ids []string, image bool) string {
	var fallback, preferredCodex string
	for _, candidate := range ids {
		if candidate == "gpt-tts" || candidate == "gpt-transcribe" || IsImageModel(candidate) != image {
			continue
		}
		if !image {
			if candidate == publicTextID(s.config.DefaultModel) {
				return candidate
			}
		} else {
			name, _, route := imageAlias(candidate)
			if route == "codex" && name == s.config.Image.CodexImageModel && preferredCodex == "" {
				preferredCodex = candidate
			}
			if candidate == s.config.ImageModelName {
				return candidate
			}
		}
		if fallback == "" || candidate == "gpt-image-2" {
			fallback = candidate
		}
	}
	if image && preferredCodex != "" {
		return preferredCodex
	}
	if !image && id.Role == "admin" {
		return "auto"
	}
	return fallback
}

func (s *AIService) ResolveModel(ctx context.Context, id Identity, name string, image bool) (string, error) {
	name = publicTextID(name)
	automatic := name == "" || name == "auto"
	if !automatic && (!validModel(CanonicalModel(name)) || !id.Permits(name) || slices.Contains(s.config.DisabledModels, CanonicalModel(name)) || image && !IsImageModel(name)) {
		return "", ErrModelDenied
	}
	if automatic && id.Role == "admin" && !image && s.config.DefaultModel == "auto" {
		return "auto", nil
	}
	// Resolve legacy plan-prefixed IDs without advertising duplicate models.
	if _, plan, route := imageAlias(name); plan != "" && route == "codex" {
		if _, err := s.catalog.imageAccounts(ctx, id, name); err != nil {
			return "", err
		}
		return name, nil
	}
	ids, err := s.catalog.Visible(ctx, id, false)
	if err != nil {
		return "", err
	}
	if automatic {
		name = s.catalog.Preferred(id, ids, image)
	}
	if name == "auto" && id.Role == "admin" && !image {
		return name, nil
	}
	if name == "" || !slices.Contains(ids, name) {
		return "", ErrModelDenied
	}
	return name, nil
}
