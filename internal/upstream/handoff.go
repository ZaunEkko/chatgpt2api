package upstream

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errStreamHandoff = errors.New("stream handoff")
var ErrEmptyCompletion = errors.New("模型提前结束，未返回正文。请尝试自动思考或换一个模型。")

// A handoff ends the initial SSE connection before the text is ready.
// Read the same turn on the same account; never submit the prompt again.
func finishHandoff(ctx context.Context, id, userID string, fetch func(context.Context, string) (map[string]any, error), delta func(string) error) (string, string, error) {
	if _, err := uuid.Parse(id); err != nil || userID == "" {
		return id, "", errors.New("无法确认本轮对话，请重试。")
	}
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for delay := time.Duration(0); ; delay = min(delay+500*time.Millisecond, 3*time.Second) {
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return id, "", ctx.Err()
			}
			return id, "", errors.New("等待模型回复超时，请稍后重试。")
		case <-time.After(delay):
		}
		detail, err := fetch(wait, id)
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
		if state == "finished_partial_completion" && text == "" {
			return id, "", ErrEmptyCompletion
		}
		if text != "" {
			if delta != nil {
				err = delta(text)
			}
			return id, mid, err
		}
	}
}

// Historical messages, unfinished drafts and hidden/tool output must not
// be interpreted as the reply to this request.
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
