package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrTurnConflict = errors.New("对话已变化，请重新打开后再发送")

// Offset is the number of messages the sender saw, not a client-supplied
// replacement for the whole conversation. An ID of zero starts a new thread.
type StudioTurn struct {
	ID           int64          `json:"id"`
	Offset       int            `json:"offset"`
	Title        string         `json:"title"`
	RetryIndex   int            `json:"retry_index"`
	RetryMessage int            `json:"retry_message"`
	Question     any            `json:"-"`
	Image        map[string]any `json:"-"`
}

func lockedConversation(tx *gorm.DB, owner string, id int64) (Conversation, []any, error) {
	var row Conversation
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id = ? AND id = ?", owner, id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	if err != nil {
		return row, nil, err
	}
	messages, ok := row.Messages.([]any)
	if !ok {
		return row, nil, ErrTurnConflict
	}
	return row, messages, nil
}

func storeMessages(tx *gorm.DB, row Conversation, messages []any) (int64, error) {
	row.Messages = messages
	row.UpdatedAt = time.Now().UTC()
	if row.ID == 0 {
		row.CreatedAt = row.UpdatedAt
		err := tx.Create(&row).Error
		return row.ID, err
	}
	result := tx.Model(&row).Where("owner_id = ?", row.OwnerID).Select("Messages", "UpdatedAt", "Type", "Model").Updates(&row)
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected != 1 {
		return 0, ErrTurnConflict
	}
	return row.ID, nil
}

func (t StudioTurn) append(tx *gorm.DB, owner, kind, model string, reply map[string]any) (int64, error) {
	row := Conversation{OwnerID: owner, Title: t.Title, Extra: map[string]any{}}
	var messages []any
	if t.ID != 0 {
		var err error
		row, messages, err = lockedConversation(tx, owner, t.ID)
		if err != nil {
			return 0, err
		}
	}
	if t.Offset != len(messages) {
		return 0, ErrTurnConflict
	}
	row.Type, row.Model = kind, model
	messages = append(messages, map[string]any{"role": "user", "content": t.Question}, reply)
	return storeMessages(tx, row, messages)
}

// A reply can finish after another tab has appended a turn. Only touch its
// own slot, and never recreate a deleted conversation.
func (r *Repository) BeginChat(ctx context.Context, owner, model, token string, t StudioTurn) (id int64, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var e error
		id, e = t.append(tx, owner, "chat", model, map[string]any{"role": "assistant", "content": "", "pending_chat": token, "pending_since": time.Now().UnixMilli()})
		return e
	})
	return
}

func (r *Repository) FinishChat(ctx context.Context, owner string, id int64, token, text string, interrupted bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, ms, err := lockedConversation(tx, owner, id)
		if err != nil {
			return err
		}
		for _, v := range ms {
			m, _ := v.(map[string]any)
			if token != "" && m["pending_chat"] == token {
				delete(m, "pending_chat")
				delete(m, "pending_since")
				m["content"] = text
				if interrupted {
					m["interrupted"] = true
				}
				_, err = storeMessages(tx, row, ms)
				return err
			}
		}
		return ErrTurnConflict
	})
}

func (t StudioTurn) bindImage(tx *gorm.DB, task *Task) error {
	id := strconv.FormatInt(task.ID, 10)
	parts := make([]any, task.OutputCount)
	for i := range parts {
		parts[i] = map[string]any{"type": "image_task", "index": i + 1, "task_id": id, "status": "queued"}
	}
	var history int64
	position := int64(t.Offset + 2)
	if t.RetryIndex > 0 {
		row, ms, err := lockedConversation(tx, task.OwnerID, t.ID)
		if err != nil {
			return err
		}
		if task.OutputCount != 1 || t.Offset != len(ms) || t.RetryMessage < 0 || t.RetryMessage >= len(ms) {
			return ErrTurnConflict
		}
		m, _ := ms[t.RetryMessage].(map[string]any)
		ps, _ := m["content"].([]any)
		if t.RetryIndex > len(ps) {
			return ErrTurnConflict
		}
		p, _ := ps[t.RetryIndex-1].(map[string]any)
		if p["type"] != "image_task" || p["status"] != "error" {
			return ErrTurnConflict
		}
		parts[0].(map[string]any)["index"] = t.RetryIndex
		ps[t.RetryIndex-1] = parts[0]
		position = int64(t.RetryMessage + 1)
		history, err = storeMessages(tx, row, ms)
		if err != nil {
			return err
		}
	} else {
		var err error
		history, err = t.append(tx, task.OwnerID, "image", task.Model, map[string]any{"role": "assistant", "content": parts, "image_turn": t.Image})
		if err != nil {
			return err
		}
	}
	task.HistoryID, task.TurnID = &history, &position
	return nil
}

func finishStudioImage(tx *gorm.DB, task Task, items []TaskResult) error {
	if task.HistoryID == nil || task.TurnID == nil {
		return nil
	}
	row, ms, err := lockedConversation(tx, task.OwnerID, *task.HistoryID)
	// Legacy tasks also have history IDs that need not identify a conversation.
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrTurnConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	pos := *task.TurnID - 1
	if pos < 0 || pos >= int64(len(ms)) {
		return nil
	}
	m, _ := ms[pos].(map[string]any)
	ps, _ := m["content"].([]any)
	n := 0
	for _, raw := range ps {
		p, _ := raw.(map[string]any)
		if p["type"] != "image_task" || p["task_id"] != strconv.FormatInt(task.ID, 10) {
			continue
		}
		p["status"], p["error"] = "error", task.Error
		for _, result := range items {
			if result.Position == n {
				p["status"], p["url"] = "success", result.URL
				delete(p, "error")
				break
			}
		}
		n++
	}
	if n == 0 {
		return nil
	}
	_, err = storeMessages(tx, row, ms)
	return err
}
