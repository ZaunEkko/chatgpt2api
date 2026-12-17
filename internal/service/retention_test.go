package service

import (
	"os"
	"testing"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func TestZeroRetentionPreservesOldImagesAndHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CHATGPT2API_AUTH_KEY", "local-only")
	t.Setenv("DATABASE_URL", "")
	ctx := t.Context()
	cfg, err := config.Load("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cfg.Update(map[string]any{"image_retention_days": 0.0}); err != nil {
		t.Fatal(err)
	}
	if _, err = cfg.Update(map[string]any{"image_retention_days": -1.0}); err == nil {
		t.Fatal("negative retention accepted")
	}
	cfg, err = config.Load("config.yaml")
	if err != nil || cfg.RetentionDays() != 0 {
		t.Fatal("permanent retention was not persisted", err)
	}
	repo, err := repository.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	images := NewImageService(repo, cfg)
	tasks := NewTaskService(repo, nil, cfg)
	old := time.Now().AddDate(-1, 0, 0)
	if err = os.MkdirAll(images.root, 0700); err != nil {
		t.Fatal(err)
	}
	img := images.root + "/old.png"
	if err = os.WriteFile(img, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(img, old, old); err != nil {
		t.Fatal(err)
	}
	task, err := repo.SaveTask(ctx, repository.Task{OwnerID: "test", Status: "success", CreatedAt: old, UpdatedAt: old})
	if err != nil {
		t.Fatal(err)
	}
	if err = images.CleanupExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(img); err != nil {
		t.Fatal("deleted permanent image", err)
	}
	if items, _, err := tasks.List(ctx, "test", []int64{task.ID}, nil); err != nil || len(items) != 1 {
		t.Fatal("deleted history", err)
	}
	if _, err = cfg.Update(map[string]any{"image_retention_days": 1}); err != nil {
		t.Fatal(err)
	}
	if err = images.CleanupExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(img); !os.IsNotExist(err) {
		t.Fatal("expired image still present")
	}
	if items, _, err := tasks.List(ctx, "test", nil, nil); err != nil || len(items) != 0 {
		t.Fatal("expired task still present", err)
	}
}
