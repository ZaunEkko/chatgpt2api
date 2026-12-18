package upstream

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
)

func TestHandoffStreamsOnlyNewVisibleText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const cid = "00000000-0000-4000-8000-000000000247"
		raw := `data: {"conversation_id":"` + cid + `","message":{"id":"out","author":{"role":"assistant"},"channel":"final","content":{"parts":["日"]}}}
data: {"type":"stream_handoff"}
data: [DONE]
`
		var chunks []string
		emit := func(s string) error { chunks = append(chunks, s); return nil }
		id, mid, err := readConversationSSEWithMessage(strings.NewReader(raw), emit, true)
		var partial *partialHandoff
		if !errors.As(err, &partial) || partial.text != "日" || mid != "out" {
			t.Fatal(id, mid, err)
		}
		fetches := 0
		_, _, err = finishHandoff(t.Context(), id, "input", mid, partial.text, func(context.Context, string) (map[string]any, error) {
			fetches++
			msg := map[string]any{"id": "out", "author": map[string]any{"role": "assistant"}, "channel": "final", "status": "in_progress"}
			switch fetches {
			case 1:
				msg["metadata"] = map[string]any{"is_visually_hidden_from_conversation": true}
				msg["content"] = map[string]any{"parts": []any{"日hidden"}}
			case 2, 3:
				msg["content"] = map[string]any{"parts": []any{"日出"}}
			case 4:
				if strings.Join(chunks, "/") != "日/出" {
					t.Fatal("buffered or replayed text", chunks)
				}
				msg["status"] = "finished_successfully"
				msg["content"] = map[string]any{"parts": []any{"日出。"}}
			default:
				t.Fatal("polled past completion")
			}
			return map[string]any{"messages": []any{map[string]any{"id": "input", "author": map[string]any{"role": "user"}}, msg}}, nil
		}, emit)
		if err != nil || strings.Join(chunks, "/") != "日/出/。" {
			t.Fatal(err, chunks)
		}
	})
}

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
	_, mid, err := finishHandoff(t.Context(), id, "input", "", "", func(_ context.Context, conversation string) (map[string]any, error) {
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
	_, _, err = finishHandoff(t.Context(), id, "input", "", "", func(context.Context, string) (map[string]any, error) { return detail, nil }, nil)
	if err == nil || errors.Is(err, ErrEmptyCompletion) {
		t.Fatal("failed response must not be retried")
	}
}
