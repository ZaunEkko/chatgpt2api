package service

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/upstream"
)

// Codex image limits are independent of the Web quota in the accounts table.
type imageCooldowns struct {
	mu    sync.Mutex
	until map[int64]time.Time
}

func (c *imageCooldowns) mark(id int64, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until == nil {
		c.until = make(map[int64]time.Time)
	}
	if until.After(c.until[id]) {
		c.until[id] = until
	}
}

// eligible belongs to this request. Only its own accounts affect Retry-After.
func (c *imageCooldowns) exclude(eligible map[int64]string, now time.Time) *ImageError {
	c.mu.Lock()
	defer c.mu.Unlock()
	var first time.Time
	for id, until := range c.until {
		if !until.After(now) {
			delete(c.until, id)
			continue
		}
		if _, ok := eligible[id]; ok {
			delete(eligible, id)
			if first.IsZero() || until.Before(first) {
				first = until
			}
		}
	}
	if len(eligible) == 0 && !first.IsZero() {
		return upstreamImageLimit(int(math.Ceil(first.Sub(now).Seconds())))
	}
	return nil
}

func upstreamImageLimit(seconds int) *ImageError {
	return &ImageError{Err: errors.New("上游生图额度暂时受限，请稍后重试。"), Status: http.StatusTooManyRequests, Type: "rate_limit_error", Code: "upstream_rate_limit", RetryAfter: seconds}
}

func imageRetryDelay(err *upstream.UpstreamHTTPError, now time.Time) int {
	var body struct {
		Error struct {
			ResetIn int64 `json:"resets_in_seconds"`
			ResetAt int64 `json:"resets_at"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(err.Body), &body)
	seconds, _ := strconv.ParseInt(err.RetryAfter, 10, 64)
	if when, e := http.ParseTime(err.RetryAfter); e == nil {
		seconds = when.Unix() - now.Unix()
	}
	for _, v := range []int64{body.Error.ResetIn, body.Error.ResetAt - now.Unix(), seconds} {
		if v > 0 && v <= 7*24*3600 {
			return int(v)
		}
	}
	return 60
}
