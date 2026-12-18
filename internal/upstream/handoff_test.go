package upstream

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHandoffRestoresOnlyMatchingFinalAnswer(t *testing.T) {
	const cid = "00000000-0000-4000-8000-000000000247"
	const raw = "data: not-json\n\ndata:{\"type\":\"resume_conversation_token\",\"conversation_id\":\"" + cid + "\"}\n\ndata: {\"type\":\"stream_handoff\"}\n\n"
	id, _, err := readConversationSSEWithMessage(strings.NewReader(raw+"data: [DONE]\n"), nil, true)
	if !errors.Is(err, errStreamHandoff) || id != cid {
		t.Fatal(err)
	}
	if _, _, err := readConversationSSEWithMessage(strings.NewReader(raw), nil, false); err != nil {
		t.Fatal("image stream misclassified")
	}
	if _, _, err := readConversationSSEWithMessage(strings.NewReader(raw+"data: {\"type\":\"error\"}\n"), nil, true); errors.Is(err, errStreamHandoff) {
		t.Fatal("upstream error masked")
	}
	user := map[string]any{"author": map[string]any{"role": "user"}, "id": "input"}
	reply := map[string]any{"id": "output", "author": map[string]any{"role": "assistant"}, "content": map[string]any{"parts": []any{"ok"}}, "end_turn": true, "status": "finished_successfully", "channel": "final"}
	detail := map[string]any{"messages": []any{user, reply}}
	var got string
	_, mid, err := finishHandoff(t.Context(), id, "input", func(_ context.Context, conversation string) (map[string]any, error) {
		if conversation != cid {
			t.Fatal("wrong conversation")
		}
		return detail, nil
	}, func(s string) error { got += s; return nil })
	if mid != "output" || got != "ok" || err != nil {
		t.Fatal(mid, got, err)
	}
	if _, _, done := handoffAnswer(detail, "different"); done != "" {
		t.Fatal("wrong turn")
	}
	reply["channel"] = "analysis"
	if _, _, done := handoffAnswer(detail, "input"); done != "" {
		t.Fatal("internal answer")
	}
	reply["channel"] = "final"
	reply["status"] = "finished_partial_completion"
	if _, text, done := handoffAnswer(detail, "input"); done != "finished_partial_completion" || text != "" {
		t.Fatal("terminal response")
	}
	reply["status"] = "failed"
	_, _, err = finishHandoff(t.Context(), id, "input", func(context.Context, string) (map[string]any, error) { return detail, nil }, nil)
	if err == nil || errors.Is(err, ErrEmptyCompletion) {
		t.Fatal("failed response must not be retried")
	}
}
