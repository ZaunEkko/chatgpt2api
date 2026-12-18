package service

import (
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func TestImageTaskResultFailureDoesNotPublishSuccess(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	repo, err := repository.Open("sqlite:///tasks.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	svc := NewTaskService(repo, nil, nil)
	enqueue := func(model string) repository.Task {
		t.Helper()
		task, err := repo.EnqueueTask(ctx, repository.Task{OwnerID: "one", Status: "queued", OutputCount: 3, Model: model})
		if err != nil || task.HistoryID == nil || *task.HistoryID != task.ID || task.TurnID == nil || *task.TurnID != task.ID {
			t.Fatal("incomplete queue entry", err)
		}
		return task
	}
	repo.RememberModel(ctx, "one", "chat", "chat-a")
	repo.RememberModel(ctx, "one", "image", "old")
	task := enqueue("broken")
	// Two results at the same position violate the unique index.
	svc.finishImage(ctx, task, ImageRequest{Count: 3}, []ImageResult{{Index: 0, AssetID: "a"}, {Index: 0, AssetID: "b"}})
	failed, err := repo.Task(ctx, "one", task.ID)
	if err != nil || failed.Status != "error" || failed.EndedAt == nil || len(failed.Results) != 0 {
		t.Fatal("failed result transaction was visible as success or left running", err)
	}
	if recent, err := repo.RecentModels(ctx, "one"); err != nil || recent["image"] != "old" {
		t.Fatal("failed task replaced the last working model", err)
	}
	task = enqueue("working")
	svc.finishImage(ctx, task, ImageRequest{Count: 3}, []ImageResult{{Index: 2, AssetID: "c"}, {Index: 0, AssetID: "a"}})
	partial, err := repo.Task(ctx, "one", task.ID)
	if err != nil || partial.Status != "partial" || len(partial.Results) != 2 || partial.Results[1].Position != 2 {
		t.Fatal("lost partial results", err)
	}
	if recent, err := repo.RecentModels(ctx, "one"); err != nil || recent["image"] != "working" || recent["chat"] != "chat-a" {
		t.Fatal("preferences should be independent by mode", err)
	}
	if recent, err := repo.RecentModels(ctx, "two"); err != nil || len(recent) != 0 {
		t.Fatal("preferences leaked across users", err)
	}
}
