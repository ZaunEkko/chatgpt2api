package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func TestLocalImagesExcludesThumbnails(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "2026", "08", "10")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manual.webp", "manual_thumbnail.png", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	service := &ImageService{root: root}
	items, err := service.localImages()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].rel != "2026/08/10/manual.webp" {
		t.Fatalf("unexpected local images: %#v", items)
	}
}

func TestDisabledRemoteKeepsNewImagesLocally(t *testing.T) {
	t.Chdir(t.TempDir())
	repo, err := repository.Open("sqlite:///data/images.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	cfg := &config.Config{}
	cfg.Image.Storage.Mode = "webdav"
	svc := NewImageService(repo, cfg)
	img, err := svc.SaveOwned(t.Context(), []byte("local image"), "http://localhost", Identity{ID: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Bytes(t.Context(), img.Rel)
	if err != nil || string(got) != "local image" || img.Storage != "local" {
		t.Fatal("disabled storage lost the image", err)
	}
}
