package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func historyFixture(t *testing.T) (context.Context, *ConversationService, *ImageService, *repository.Repository) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("CHATGPT2API_AUTH_KEY", "local-only")
	t.Setenv("DATABASE_URL", "")
	cfg, err := config.Load("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := repository.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	images := NewImageService(repo, cfg)
	return t.Context(), NewConversationService(repo, images), images, repo
}

func dot(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	img.SetGray(0, 0, color.Gray{Y: shade})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func record(t *testing.T, ctx context.Context, s *ConversationService, owner, prompt string, images ...[]byte) repository.Conversation {
	t.Helper()
	req := ImageRequest{Count: 1, Prompt: prompt, Model: "gpt-image-2", Images: images, ImageNames: make([]string, len(images))}
	if err := s.RecordAPIImages(ctx, owner, req, []ImageResult{{AssetID: "generated"}}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.List(ctx, owner, "")
	if err != nil || len(rows) == 0 {
		t.Fatal("record missing", err)
	}
	newest := rows[0]
	for _, row := range rows {
		if row.ID > newest.ID {
			newest = row
		}
	}
	item, err := s.Get(ctx, owner, newest.ID)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestAPIEditKeepsItsReferenceImages(t *testing.T) {
	ctx, history, images, repo := historyFixture(t)
	shared, single := dot(t, 10), dot(t, 20)
	first := record(t, ctx, history, "a", "edit one", shared, single)
	second := record(t, ctx, history, "a", "edit two", shared)
	other := record(t, ctx, history, "b", "edit three", shared)

	ids := referencedAssets(first.Messages)
	if len(ids) != 2 || referencedAssets(second.Messages)[0] != ids[0] {
		t.Fatal("references missing, reordered or stored twice", ids)
	}
	if theirs := referencedAssets(other.Messages); len(theirs) != 1 || theirs[0] == ids[0] {
		t.Fatal("two users must not share a stored file")
	}
	if _, err := images.Asset(ctx, ids[0], Identity{ID: "b", Role: "user"}); err == nil {
		t.Fatal("reference visible to another user")
	}
	file, err := images.Asset(ctx, ids[0], Identity{ID: "a", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := images.Bytes(ctx, file.Path); err != nil || !bytes.Equal(data, shared) {
		t.Fatal("stored bytes differ from the upload", err)
	}
	// The gallery holds generated work only, also after it rescans the disk.
	if gallery, err := images.List(ctx, "", "", "", ""); err != nil || len(gallery) != 0 {
		t.Fatal("uploads leaked into the gallery", len(gallery), err)
	}

	path, err := images.LocalPath(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := history.Delete(ctx, "a", first.ID); err != nil || !removed {
		t.Fatal(err)
	}
	if _, err := repo.Asset(ctx, ids[1]); err == nil {
		t.Fatal("unused reference kept after its record was deleted")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("deleted a reference another record still shows", err)
	}
	if _, err := history.Clear(ctx, "a", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("reference left on disk after clearing history")
	}
	if _, err := repo.Asset(ctx, referencedAssets(other.Messages)[0]); err != nil {
		t.Fatal("clearing one user's history removed another user's file")
	}
}

func TestAPIEditSurvivesUnreadableReference(t *testing.T) {
	ctx, history, _, _ := historyFixture(t)
	item := record(t, ctx, history, "a", "edit", []byte("<html>not an image"), dot(t, 1))
	if ids := referencedAssets(item.Messages); len(ids) != 1 {
		t.Fatal("expected only the readable image", ids)
	}
}

func TestExpiredReferenceIsStoredAgain(t *testing.T) {
	ctx, _, images, _ := historyFixture(t)
	id, err := images.SaveReference(ctx, dot(t, 3), "a")
	if err != nil {
		t.Fatal(err)
	}
	file, err := images.Asset(ctx, id, Identity{ID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := images.LocalPath(file.Path)
	old := time.Now().AddDate(-1, 0, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := images.SaveReference(ctx, dot(t, 3), "a"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.ModTime().Before(time.Now().Add(-time.Hour)) {
		t.Fatal("reusing an image must extend its retention", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if again, err := images.SaveReference(ctx, dot(t, 3), "a"); err != nil || again != id {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("cleaned reference was not restored", err)
	}
}

func TestSearchReadsPromptsButNotEncodedImages(t *testing.T) {
	ctx, history, _, _ := historyFixture(t)
	long := strings.Repeat("shared opening words ", 5) + `a "walk" row, 100% <old man> 草鞋`
	want := record(t, ctx, history, "a", long)
	record(t, ctx, history, "a", strings.Repeat("shared opening words ", 5)+"a fight row")
	record(t, ctx, history, "b", long)
	encoded := base64.StdEncoding.EncodeToString([]byte("zebra zebra zebra"))
	if _, err := history.Create(ctx, repository.Conversation{OwnerID: "a", Title: "photo", Type: "chat", Model: "m", Messages: []map[string]any{{"role": "user", "content": []map[string]any{{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + encoded}}}}}}); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"WALK", `"walk"`, "100%", "<old man>", "草鞋", "opening 草鞋"} {
		hits, err := history.Search(ctx, "a", query)
		if err != nil || len(hits) != 1 || hits[0].ID != want.ID {
			t.Fatalf("%q: %d hits, %v", query, len(hits), err)
		}
	}
	if hits, _ := history.Search(ctx, "a", "草鞋"); !strings.Contains(hits[0].Snippet, "草鞋") || !strings.HasPrefix(hits[0].Snippet, "…") {
		t.Fatal("snippet should show the match:", hits[0].Snippet)
	}
	for _, query := range []string{encoded[:6], "data:image", "walk fight", "100_", "  "} {
		if hits, err := history.Search(ctx, "a", query); err != nil || len(hits) != 0 {
			t.Fatalf("%q matched %d records, %v", query, len(hits), err)
		}
	}
}

func TestFoldersFileRecordsWithoutChangingTheirDate(t *testing.T) {
	ctx, history, _, _ := historyFixture(t)
	item := record(t, ctx, history, "a", "hero")
	theirs := record(t, ctx, history, "b", "theirs")
	box, err := history.SaveFolder(ctx, "a", 0, "  game   art ")
	if err != nil || box.Name != "game art" {
		t.Fatal(box.Name, err)
	}
	if _, err := history.SaveFolder(ctx, "a", 0, "game art"); !errors.Is(err, repository.ErrFolderExists) {
		t.Fatal("duplicate name accepted", err)
	}
	if _, err := history.SaveFolder(ctx, "b", 0, "game art"); err != nil {
		t.Fatal("names are per user", err)
	}
	for _, name := range []string{" ", strings.Repeat("长", 41)} {
		if _, err := history.SaveFolder(ctx, "a", 0, name); !errors.Is(err, ErrFolderName) {
			t.Fatal("invalid name accepted")
		}
	}
	if moved, err := history.Move(ctx, "a", []int64{item.ID, theirs.ID}, box.ID); err != nil || moved != 1 {
		t.Fatal("must move only own records", moved, err)
	}
	if _, err := history.Move(ctx, "b", []int64{theirs.ID}, box.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatal("moved into another user's folder", err)
	}
	if err := history.DeleteFolder(ctx, "b", box.ID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatal("deleted another user's folder", err)
	}
	rows, _ := history.List(ctx, "a", "")
	if rows[0].FolderID != box.ID || !rows[0].UpdatedAt.Equal(item.UpdatedAt) {
		t.Fatal("filing changed the date or was lost", rows[0])
	}
	// A save based on an older read must not take the record out again.
	stale := item
	stale.Title = "renamed"
	if _, err := history.repo.SaveConversation(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if got, _ := history.Get(ctx, "a", item.ID); got.FolderID != box.ID || got.Title != "renamed" {
		t.Fatal("saving messages undid the move")
	}
	if err := history.DeleteFolder(ctx, "a", box.ID); err != nil {
		t.Fatal(err)
	}
	if rows, _ := history.List(ctx, "a", ""); len(rows) != 1 || rows[0].FolderID != 0 {
		t.Fatal("deleting a folder must keep its records")
	}
}
