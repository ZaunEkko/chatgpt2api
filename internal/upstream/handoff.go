package upstream

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errStreamHandoff = errors.New("stream handoff")

type partialHandoff struct{ text string }

func (*partialHandoff) Error() string { return errStreamHandoff.Error() }
func (*partialHandoff) Unwrap() error { return errStreamHandoff }

var ErrEmptyCompletion = errors.New("模型提前结束，未返回正文。请尝试自动思考或换一个模型。")

// A handoff ends the initial SSE connection before the text is ready.
// Read the same turn on the same account; never submit the prompt again.
func finishHandoff(ctx context.Context, id, userID, messageID, sent string, fetch func(context.Context, string) (map[string]any, error), delta func(string) error) (string, string, error) {
	if _, err := uuid.Parse(id); err != nil || userID == "" {
		return id, "", errors.New("无法确认本轮对话，请重试。")
	}
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	delay := time.Duration(0)
	for {
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return id, "", ctx.Err()
			}
			return id, "", errors.New("等待模型回复超时，请稍后重试。")
		case <-time.After(delay):
		}
		detail, err := fetch(wait, id)
		delay = min(delay+500*time.Millisecond, 3*time.Second)
		if err != nil {
			if wait.Err() != nil {
				continue
			}
			var httpErr *UpstreamHTTPError
			if errors.As(err, &httpErr) && httpErr.StatusCode == 404 && delay < 3*time.Second {
				continue
			}
			return id, "", errors.New("暂时无法读取模型回复，请稍后重试。")
		}
		mid, text, state := handoffAnswer(detail, userID)
		if state == "failed" {
			return id, "", errors.New("模型未能完成回复，请稍后重试。")
		}
		if state == "finished_partial_completion" {
			if sent != "" {
				return id, messageID, errors.New("回复提前结束，已保留收到的内容。")
			}
			return id, "", ErrEmptyCompletion
		}
		if state == "" {
			continue
		}
		// Polls contain cumulative snapshots. Never replay a prefix, splice
		// two answers together or treat an unchanged snapshot as completion.
		if (messageID != "" && mid != messageID) || !strings.HasPrefix(text, sent) {
			if state == "finished_successfully" {
				return id, messageID, errors.New("回复内容发生变化，无法继续接收。")
			}
			continue
		}
		if len(text) > len(sent) {
			if delta != nil {
				if err := delta(text[len(sent):]); err != nil {
					return id, mid, err
				}
			}
			sent, messageID = text, mid
			delay = 500 * time.Millisecond
		}
		if state == "finished_successfully" {
			return id, mid, nil
		}
	}
}

// Only the current user's turn can produce output. For incomplete messages
// require an explicit final channel: hidden drafts and tools are not answers.
func handoffAnswer(detail map[string]any, userID string) (string, string, string) {
	messages := conversationMessages(detail)
	var mid, text string
	var state string
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		author, _ := msg["author"].(map[string]any)
		if author["role"] == "user" {
			if userID != "" && msg["id"] == userID {
				return mid, text, state
			}
			break
		}
		if state != "" || assistantMessage(map[string]any{"message": msg}) == nil {
			continue
		}
		meta, _ := msg["metadata"].(map[string]any)
		if meta["is_visually_hidden_from_conversation"] == true {
			continue
		}
		if msg["status"] == "in_progress" && msg["channel"] == "final" {
			if id, _ := msg["id"].(string); id != "" {
				mid, text, state = id, messageText(msg), "in_progress"
			}
			continue
		}
		if msg["end_turn"] == true && (msg["status"] == "finished_partial_completion" || msg["status"] == "failed") {
			state, _ = msg["status"].(string)
			continue
		}
		if msg["status"] != "finished_successfully" && !(msg["status"] == nil && msg["end_turn"] == true) {
			continue
		}
		if msg["end_turn"] == false {
			continue
		}
		if value := messageText(msg); strings.TrimSpace(value) != "" {
			state = "finished_successfully"
			mid, _ = msg["id"].(string)
			text = value
		}
	}
	return "", "", ""
}
