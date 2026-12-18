package service

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func TestSharedImageQuota(t *testing.T) {
	t.Chdir(t.TempDir())
	r, err := repository.Open("sqlite:///data/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := t.Context()
	s := &AIService{images: NewImageService(r, &config.Config{})}
	a := Identity{ID: "a", Role: "user", DailyImages: 5, MaxParallel: 2}
	ticket, err := s.reserve(ctx, a, 5)
	if err != nil || ticket.slots != 2 {
		t.Fatal(ticket, err)
	}
	if _, err := s.reserve(ctx, a, 1); err == nil {
		t.Fatal("parallel limit bypassed")
	}
	other := a
	other.ID = "b"
	b, err := s.reserve(ctx, other, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.settle(b, 0)
	if err := r.SaveGeneratedFile(ctx, repository.File{OwnerID: a.ID, Path: "test.png"}, ticket.day); err != nil {
		t.Fatal(err)
	}
	s.settle(ticket, 1)
	if err := r.DeleteFile(ctx, "test.png"); err != nil {
		t.Fatal(err)
	}
	a.MaxParallel = 0
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := s.reserve(ctx, a, 1); err == nil {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 4 {
		t.Fatalf("won %d, want 4", won.Load())
	}
	if err := r.ResetImageReservations(ctx); err != nil {
		t.Fatal(err)
	}
	budget, err := s.Budget(ctx, a)
	if err != nil || budget.Reserved != 0 || budget.Used != 1 {
		t.Fatal(budget, err)
	}
}

func TestDailyCallsSharedAcrossEndpoints(t *testing.T) {
	t.Chdir(t.TempDir())
	r, err := repository.Open("sqlite:///data/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := t.Context()
	logs := NewLogService(r)
	user := Identity{ID: "user", Role: "user", DailyAudio: 1, DailyChats: 1}
	newCall := func(path string) *CallLog { return logs.NewCallLog(user, path, "test", "test", "", time.Now()) }
	for _, pair := range [][2]string{{"/api/studio/responses", "/v1/chat/completions"}, {"/v1/audio/speech", "/api/studio/audio/transcriptions"}} {
		audio := strings.Contains(pair[0], "audio")
		a, b := newCall(pair[0]), newCall(pair[1])
		if err := a.Reserve(ctx, audio); err != nil {
			t.Fatal(err)
		}
		if err := b.Reserve(ctx, audio); !errors.Is(err, repository.ErrCallLimit) {
			t.Fatal("oversubscribed", err)
		}
		a.Close()
		if err := b.Reserve(ctx, audio); err != nil {
			t.Fatal(err)
		}
		b.Save("完成", "success", nil)
		b.Close()
		next := newCall(pair[0])
		if err := next.Reserve(ctx, audio); !errors.Is(err, repository.ErrCallLimit) {
			t.Fatal("did not charge successfully", err)
		}
		next.Close()
	}
	if len(logs.Active()) != 0 {
		t.Fatal("finished requests still listed")
	}
}
