package service

import (
	"context"
	"slices"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func TestModelVisibilityFollowsAccountAndKey(t *testing.T) {
	t.Chdir(t.TempDir())
	repo, err := repository.Open("sqlite:///data/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx := t.Context()
	f, p := "free@example.test", "plus@example.test"
	_, _, err = repo.SaveAccounts(ctx, []repository.Account{
		{Email: &f, Type: "free", Status: "正常", Quota: 1, AccessToken: "free"},
		{Email: &p, Type: "plus", Status: "正常", Quota: 1, AccessToken: "plus", IsCodex: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	accounts := NewAccountService(repo, nil)
	catalog := NewCatalogService(accounts, nil, cfg)
	variant := "gpt-image-2.6-flare"
	catalog.lookup = func(_ context.Context, a repository.Account, route string) ([]map[string]any, error) {
		if route == "codex" {
			return []map[string]any{{"slug": "controller-a"}, {"slug": "gpt-image-2"}, {"slug": variant}}, nil
		}
		if a.Type == "free" {
			return []map[string]any{{"slug": "a"}, {"slug": "reserved_gate_12"}, {"slug": "gpt-image-2.6"}, {"slug": "hidden", "is_hidden": true}}, nil
		}
		return []map[string]any{{"id": "b"}, {"slug": "other"}}, nil
	}
	id := Identity{Role: "user", Plans: []string{"free"}, Routes: []string{"web"}, AllowedModels: []string{"a", "b", "gpt-image-2", "reserved_gate_12"}}
	check := func(expected ...string) {
		t.Helper()
		ids, err := catalog.Visible(ctx, id, false)
		if err != nil || !slices.Equal(ids, expected) {
			t.Fatalf("got %v (%v), want %v", ids, err, expected)
		}
	}
	check("a", "gpt-image-2")
	if id.Permits("plus-codex-gpt-image-2") || id.Permits("codex-gpt-image-2") {
		t.Fatal("escaped plan or route")
	}
	id.Plans = []string{"plus"}
	id.Routes = []string{"codex"}
	check("b", "codex-gpt-image-2", "plus-codex-gpt-image-2")
	if id.Permits("team-codex-gpt-image-2") || id.Permits("gpt-image-2") {
		t.Fatal("unexpected plan or route")
	}
	id.AllowedModels = append(id.AllowedModels, variant, "gpt-image-2.6-sunburst")
	check("b", "codex-gpt-image-2", "plus-codex-gpt-image-2", "plus-gpt-image-2.6-flare")
	if _, err := catalog.imageAccounts(ctx, id, "plus-gpt-image-2.6-sunburst"); err == nil {
		t.Fatal("unlisted variant allowed")
	}
	variant = "gpt-image-2.6-sunburst"
	entries, _, err := catalog.Snapshot(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ID == "gpt-image-2.6" || e.ID == "reserved_gate_12" || e.ID == "hidden" || e.ID == "gpt-image-2.6-flare" {
			t.Fatal("stale or hidden model", e)
		}
	}
	check("b", "codex-gpt-image-2", "plus-codex-gpt-image-2", "plus-gpt-image-2.6-sunburst")
	allowed, err := catalog.imageAccounts(ctx, id, "plus-gpt-image-2.6-sunburst")
	if err != nil || len(allowed) != 1 {
		t.Fatal("wrong image account scope", allowed, err)
	}
	cfg.DisabledModels = []string{"gpt-image-2", variant}
	check("b")
	id.AllowedModels = nil
	check()
}
