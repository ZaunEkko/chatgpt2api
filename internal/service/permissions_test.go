package service

import (
	"context"
	"slices"
	"testing"
	"time"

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
	cfg.ImageModelName = variant
	cfg.DefaultModel = "b"
	if catalog.Preferred(id, []string{"a", "gpt-image-2"}, true) != "gpt-image-2" || catalog.Preferred(id, []string{"a", "gpt-image-2"}, false) != "a" {
		t.Fatal("defaults escaped user scope")
	}
	if catalog.Preferred(id, []string{"gpt-image-2", variant}, true) != variant {
		t.Fatal("ignored global image setting")
	}
	rows, partial, err := catalog.ProbeText(ctx, []string{"free"})
	if err != nil || partial || len(rows) != 1 || rows[0].ID != "a" {
		t.Fatalf("probe: %+v, %v", rows, err)
	}
	if id.Permits("plus-codex-gpt-image-2") || id.Permits("codex-gpt-image-2") {
		t.Fatal("escaped plan or route")
	}
	id.Plans = []string{"plus"}
	id.Routes = []string{"codex"}
	check("b", "codex-gpt-image-2")
	if id.Permits("team-codex-gpt-image-2") || id.Permits("gpt-image-2") {
		t.Fatal("unexpected plan or route")
	}
	id.AllowedModels = append(id.AllowedModels, variant, "gpt-image-2.6-sunburst")
	check("b", "codex-gpt-image-2", "gpt-image-2.6-flare")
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
	check("b", "codex-gpt-image-2", "gpt-image-2.6-sunburst")
	allowed, err := catalog.imageAccounts(ctx, id, "plus-gpt-image-2.6-sunburst")
	if err != nil || len(allowed) != 1 {
		t.Fatal("wrong image account scope", allowed, err)
	}
	cfg.DisabledModels = []string{"gpt-image-2", variant}
	check("b")
	id.AllowedModels = nil
	check()
}

func TestImagePresetsAndAccountAliases(t *testing.T) {
	t.Chdir(t.TempDir())
	repo, err := repository.Open("sqlite:///data/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	free, plus := "free@example.test", "plus@example.test"
	ctx := t.Context()
	_, _, err = repo.SaveAccounts(ctx, []repository.Account{
		{Email: &free, Type: "free", Status: "正常", AccessToken: "free", Quota: 1},
		{Email: &plus, Type: "plus", Status: "正常", AccessToken: "plus", Quota: 1, IsCodex: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	catalog := NewCatalogService(NewAccountService(repo, nil), nil, &config.Config{})
	catalog.lookup = func(_ context.Context, a repository.Account, route string) ([]map[string]any, error) {
		if route == "codex" {
			return []map[string]any{{"slug": "controller"}}, nil
		}
		return []map[string]any{{"slug": "gpt-5.6-luna-wm"}, {"slug": "gpt-5-6-mini"}, {"slug": "gpt-5-6-t-mini-mini"}}, nil
	}
	const variant = "gpt-image-2.6-sunburst"
	id := Identity{Role: "user", Plans: []string{"free", "plus"}, Routes: []string{"web"}, AllowedModels: []string{"gpt-image-2", variant}}
	models, err := catalog.Visible(ctx, id, false)
	if err != nil || !slices.Equal(models, []string{"gpt-image-2"}) || id.Permits(variant) {
		t.Fatal("web-only key exposed native model", models, err)
	}
	id.Routes = []string{"codex"}
	id.AllowedModels = []string{variant, "gpt-5.6-luna"}
	models, err = catalog.Visible(ctx, id, false)
	if err != nil || !slices.Equal(models, []string{"gpt-5.6-luna", variant}) {
		t.Fatal("wrong grants", models, err)
	}
	targets, err := catalog.textAccounts(ctx, id, "gpt-5.6-luna")
	if err != nil || len(targets) != 1 {
		t.Fatal("work mode routed to Free", targets, err)
	}
	for _, name := range targets {
		if name != "gpt-5.6-luna-wm" {
			t.Fatal(name)
		}
	}
	id.Plans = []string{"free"}
	if _, err := catalog.imageAccounts(ctx, id, variant); err == nil {
		t.Fatal("Free received Codex image model")
	}
	entered, done, finished := make(chan struct{}, 2), make(chan struct{}), make(chan struct{})
	catalog.lookup = func(ctx context.Context, a repository.Account, route string) ([]map[string]any, error) {
		if route == "web" {
			entered <- struct{}{}
			<-done
		}
		return nil, nil
	}
	catalog.expiresAt = time.Now().Add(-time.Minute)
	go func() { defer close(finished); catalog.Snapshot(ctx, false) }()
	<-entered
	select {
	case <-finished:
	case <-time.After(time.Second):
		close(done)
		t.Fatal("first reader waited for upstream")
	}
	catalog.mu.Lock()
	refreshDone := catalog.refreshing
	catalog.mu.Unlock()
	readCtx, cancel := context.WithTimeout(ctx, time.Second)
	_, _, err = catalog.Snapshot(readCtx, false)
	cancel()
	close(done)
	<-refreshDone
	if err != nil {
		t.Fatal("cached reader blocked behind manual refresh", err)
	}
}
