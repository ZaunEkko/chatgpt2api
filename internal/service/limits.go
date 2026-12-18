package service

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

type imageGate struct {
	mu   sync.Mutex
	busy map[string]int
}
type imageTicket struct {
	owner, day   string
	slots, count int
}

func (g *imageGate) acquire(id Identity, n int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if id.MaxParallel > 0 {
		n = min(n, id.MaxParallel-g.busy[id.ID])
	}
	if n <= 0 {
		return 0
	}
	if g.busy == nil {
		g.busy = make(map[string]int)
	}
	g.busy[id.ID] += n
	return n
}
func (g *imageGate) release(t *imageTicket) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.busy[t.owner] -= t.slots
	if g.busy[t.owner] <= 0 {
		delete(g.busy, t.owner)
	}
}

// Acquire once before enqueueing a studio task or executing an API batch.
// The batch can run in waves when n is larger than the user's concurrency.
func (s *AIService) reserve(ctx context.Context, id Identity, n int) (*imageTicket, error) {
	if n < 1 || n > 10 {
		return nil, errors.New("图片数量应为 1 到 10 张")
	}
	t := &imageTicket{owner: id.ID, slots: s.gate.acquire(id, n), count: n}
	if t.slots == 0 {
		return nil, &ImageError{Status: 429, Type: "rate_limit_error", Code: "image_concurrency", Err: errors.New("生图并发已满，请等待当前任务完成")}
	}
	if id.Role != "admin" {
		t.day = time.Now().Format(time.DateOnly)
		if err := s.images.repo.ReserveImages(ctx, id.ID, t.day, n, id.DailyImages); err != nil {
			s.gate.release(t)
			if errors.Is(err, repository.ErrDailyLimit) {
				return nil, &ImageError{Status: 429, Type: "rate_limit_error", Code: "daily_image_limit", Err: err}
			}
			return nil, err
		}
	}
	return t, nil
}
func (s *AIService) settle(t *imageTicket, completed int) {
	defer s.gate.release(t)
	if t.day != "" && completed < t.count {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.images.repo.ReleaseImages(ctx, t.owner, t.day, t.count-completed); err != nil {
			log.Printf("release image quota: %T", err)
		}
	}
}

type ImageBudget struct {
	DailyChats int      `json:"daily_chats"`
	DailyAudio int      `json:"daily_audio"`
	Chats      int      `json:"chats"`
	Audio      int      `json:"audio"`
	External   []string `json:"external"`
	Limit      int      `json:"daily_images"`
	Used       int      `json:"used"`
	Reserved   int      `json:"reserved"`
	Parallel   int      `json:"max_parallel"`
	Active     int      `json:"active"`
}

func (s *AIService) Budget(ctx context.Context, id Identity) (ImageBudget, error) {
	d, err := s.images.repo.ImageDay(ctx, id.ID, time.Now().Format(time.DateOnly))
	s.gate.mu.Lock()
	defer s.gate.mu.Unlock()
	return ImageBudget{id.DailyChats, id.DailyAudio, d.Chats, d.Audio, id.External, id.DailyImages, d.Used, d.Reserved, id.MaxParallel, s.gate.busy[id.ID]}, err
}
