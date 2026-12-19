package service

import (
	"net/http"
	"testing"
	"time"

	chatgpt "github.com/ZaunEkko/chatgpt2api/internal/upstream"
)

func TestCodexImageLimitOnlyExcludesAffectedAccounts(t *testing.T) {
	now := time.Unix(1797575453, 0)
	e := &chatgpt.UpstreamHTTPError{StatusCode: 429, Body: `{"error":{"type":"usage_limit_reached","resets_in_seconds":2707}}`}
	limit := newImageError(e)
	if limit.Status != 429 || limit.Code != "upstream_rate_limit" || limit.RetryAfter != 2707 || !imageRetryable(limit) {
		t.Fatalf("unexpected API error: %+v", limit)
	}
	var c imageCooldowns
	c.mark(3, now.Add(5*time.Second)) // not in the permitted pool
	c.mark(1, now.Add(2707*time.Second))
	eligible := map[int64]string{1: "a", 2: "b"}
	if c.exclude(eligible, now) != nil || len(eligible) != 1 || eligible[2] != "b" {
		t.Fatal("should switch to the other eligible account")
	}
	c.mark(2, now.Add(30*time.Second))
	if next := c.exclude(map[int64]string{1: "a", 2: "b"}, now); next == nil || next.RetryAfter != 30 {
		t.Fatal("wrong earliest reset")
	}
	if c.exclude(map[int64]string{2: "b"}, now.Add(30*time.Second)) != nil {
		t.Fatal("did not restore account after reset")
	}
	if mismatch := newImageError(chatgpt.ErrImageModelMismatch); mismatch.Status != 422 || imageRetryable(mismatch) {
		t.Fatal("a completed generation must not trigger another attempt")
	}
}

func TestNewImageErrorPrepareRejection(t *testing.T) {
	err := &chatgpt.UpstreamHTTPError{Context: "/backend-api/f/conversation/prepare", StatusCode: http.StatusUnprocessableEntity, Body: `{"detail":"Invalid conversation body"}`}
	imageErr := newImageError(err)
	if imageErr.Status != http.StatusUnprocessableEntity || imageErr.Type != "invalid_request_error" || imageErr.Code != "upstream_prepare_rejected" {
		t.Fatalf("status=%d type=%q code=%q", imageErr.Status, imageErr.Type, imageErr.Code)
	}
	if imageRetryable(imageErr) {
		t.Fatal("prepare rejection must not switch accounts")
	}
}

func TestNewImageErrorKeepsOtherUpstreamErrors(t *testing.T) {
	err := &chatgpt.UpstreamHTTPError{Context: "/backend-api/f/conversation", StatusCode: http.StatusUnprocessableEntity, Body: "unexpected"}
	imageErr := newImageError(err)
	if imageErr.Status != http.StatusServiceUnavailable || imageErr.Code != "upstream_error" {
		t.Fatalf("status=%d code=%q", imageErr.Status, imageErr.Code)
	}
	if !imageRetryable(imageErr) {
		t.Fatal("generic upstream failure should stay retryable")
	}
}

func TestUpstreamRequestErrorBecomes400(t *testing.T) {
	body := `{"error":{"message":"GIF output is not enabled for the model 'gpt-image-2-codex'.","type":"image_generation_user_error","param":"tools","code":"invalid_value"}}`
	imageErr := newImageError(&chatgpt.UpstreamHTTPError{Context: "/backend-api/codex/responses", StatusCode: http.StatusBadRequest, Body: body})
	if imageErr.Status != http.StatusBadRequest || imageErr.Type != "invalid_request_error" || imageErr.Code != "invalid_value" || imageErr.Param != "tools" {
		t.Fatalf("status=%d type=%q code=%q param=%v", imageErr.Status, imageErr.Type, imageErr.Code, imageErr.Param)
	}
	if imageErr.Error() != "GIF output is not enabled for the model 'gpt-image-2-codex'." {
		t.Fatal("upstream message must reach the client unchanged:", imageErr.Error())
	}
	if imageRetryable(imageErr) {
		t.Fatal("an invalid request must not be retried on another account")
	}
	// A 400 that does not blame the request stays a retryable upstream failure.
	other := newImageError(&chatgpt.UpstreamHTTPError{Context: "/backend-api/codex/responses", StatusCode: http.StatusBadRequest, Body: `{"error":{"message":"account suspended","type":"account_error"}}`})
	if other.Status != http.StatusServiceUnavailable || !imageRetryable(other) {
		t.Fatalf("status=%d retryable=%v", other.Status, imageRetryable(other))
	}
}
