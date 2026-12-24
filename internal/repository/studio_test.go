package repository

import (
	"errors"
	"testing"
	"time"
)

func TestStudioHistorySurvivesRefreshAndInterleavedTurns(t *testing.T) {
	t.Chdir(t.TempDir())
	r, err := Open("sqlite:///history.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := t.Context()
	task := Task{OwnerID: "one", Type: "image_generation", Status: "queued", Model: "gpt-image-2", OutputCount: 3}
	turn := StudioTurn{Title: "batch", Question: "draw", Image: map[string]any{"model": task.Model}}
	batch, err := r.EnqueueStudioTask(ctx, task, &turn)
	if err != nil {
		t.Fatal(err)
	}
	id := *batch.HistoryID
	read := func() []any {
		t.Helper()
		row, err := r.Conversation(ctx, "one", id)
		if err != nil {
			t.Fatal(err)
		}
		return row.Messages.([]any)
	}
	parts := func() []any { return read()[1].(map[string]any)["content"].([]any) }
	if len(parts()) != 3 || parts()[1].(map[string]any)["status"] != "queued" {
		t.Fatal("refresh lost accepted batch")
	}
	turn.ID = id
	if _, err = r.EnqueueStudioTask(ctx, task, &turn); !errors.Is(err, ErrTurnConflict) {
		t.Fatalf("stale submit: %v", err)
	}
	if n, _ := r.CountActiveTasks(ctx, "one"); n != 1 {
		t.Fatal("conflict enqueued a billable task")
	}
	turn.Offset = 2
	other := task
	other.OwnerID = "two"
	if _, err = r.EnqueueStudioTask(ctx, other, &turn); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner: %v", err)
	}
	if _, err = r.BeginChat(ctx, "two", "chat", "x", turn); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-user chat")
	}
	turn.Question = "hello"
	if _, err = r.BeginChat(ctx, "one", "chat", "q", turn); err != nil {
		t.Fatal(err)
	}
	batch.Status = "partial"
	if err = r.CompleteTask(ctx, batch, []TaskResult{{Position: 0, URL: "/assets/a"}, {Position: 2, URL: "/assets/c"}}); err != nil {
		t.Fatal(err)
	}
	if err = r.FinishChat(ctx, "one", id, "q", "world", false); err != nil {
		t.Fatal(err)
	}
	if parts()[1].(map[string]any)["status"] != "error" || parts()[2].(map[string]any)["url"] != "/assets/c" {
		t.Fatal("lost sparse results")
	}
	task.OutputCount = 1
	turn.RetryIndex, turn.RetryMessage, turn.Offset = 2, 1, 4
	retry, err := r.EnqueueStudioTask(ctx, task, &turn)
	if err != nil {
		t.Fatal(err)
	}
	retry.Status = "success"
	if err = r.CompleteTask(ctx, retry, []TaskResult{{Position: 0, URL: "/assets/b"}}); err != nil {
		t.Fatal(err)
	}
	row, _ := r.Conversation(ctx, "one", id)
	if parts()[1].(map[string]any)["url"] != "/assets/b" || row.Model != "chat" || len(read()) != 4 || read()[3].(map[string]any)["content"] != "world" {
		t.Fatal("late retry overwrote chat")
	}
	if _, err = r.DeleteConversation(ctx, "one", id); err != nil {
		t.Fatal(err)
	}
	if err = r.CompleteTask(ctx, retry, []TaskResult{{Position: 0, URL: "/assets/b"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Conversation(ctx, "one", id); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted history recreated")
	}
	again, err := r.EnqueueStudioTask(ctx, task, &StudioTurn{Title: "restart", Question: "restart"})
	if err != nil {
		t.Fatal(err)
	}
	id = *again.HistoryID
	if err := r.FailRunningTasks(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if parts()[0].(map[string]any)["status"] != "error" {
		t.Fatal("restarted task still pending in history")
	}
}
