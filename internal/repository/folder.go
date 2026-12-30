package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

var ErrFolderExists = errors.New("已有同名文件夹")

// Folder is a user's own grouping of conversations. Conversations with a zero
// FolderID stay in the date-ordered timeline.
type Folder struct {
	ID        int64     `gorm:"primaryKey"`
	OwnerID   string    `gorm:"size:255;not null;index"`
	Name      string    `gorm:"size:255;not null"`
	CreatedAt time.Time `gorm:"not null"`
}

func (Folder) TableName() string { return "conversation_folders" }

func (r *Repository) Folders(ctx context.Context, ownerID string) ([]Folder, error) {
	var items []Folder
	err := r.db.WithContext(ctx).Where("owner_id = ?", ownerID).Order("created_at, id").Find(&items).Error
	return items, err
}

func folder(tx *gorm.DB, ownerID string, id int64) (Folder, error) {
	var item Folder
	err := tx.Where("owner_id = ? AND id = ?", ownerID, id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	return item, err
}

// SaveFolder creates a folder when id is zero and renames it otherwise.
func (r *Repository) SaveFolder(ctx context.Context, ownerID string, id int64, name string) (item Folder, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var same int64
		if err := tx.Model(&Folder{}).Where("owner_id = ? AND name = ? AND id <> ?", ownerID, name, id).Count(&same).Error; err != nil {
			return err
		}
		if same > 0 {
			return ErrFolderExists
		}
		if id == 0 {
			item = Folder{OwnerID: ownerID, Name: name, CreatedAt: time.Now().UTC()}
			return tx.Create(&item).Error
		}
		var err error
		if item, err = folder(tx, ownerID, id); err != nil {
			return err
		}
		item.Name = name
		return tx.Model(&item).UpdateColumn("name", name).Error
	})
	return
}

// DeleteFolder keeps its conversations and returns them to the timeline.
func (r *Repository) DeleteFolder(ctx context.Context, ownerID string, id int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		item, err := folder(tx, ownerID, id)
		if err != nil {
			return err
		}
		if err := tx.Model(&Conversation{}).Where("owner_id = ? AND folder_id = ?", ownerID, id).UpdateColumn("folder_id", 0).Error; err != nil {
			return err
		}
		return tx.Delete(&item).Error
	})
}

// MoveConversations files conversations without touching updated_at, so that
// organizing old work does not make it look recent.
func (r *Repository) MoveConversations(ctx context.Context, ownerID string, ids []int64, folderID int64) (moved int64, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if folderID != 0 {
			if _, err := folder(tx, ownerID, folderID); err != nil {
				return err
			}
		}
		for start := 0; start < len(ids); start += 500 {
			batch := ids[start:min(start+500, len(ids))]
			result := tx.Model(&Conversation{}).Where("owner_id = ? AND id IN ?", ownerID, batch).UpdateColumn("folder_id", folderID)
			if result.Error != nil {
				return result.Error
			}
			moved += result.RowsAffected
		}
		return nil
	})
	return
}

// likePattern matches text as it appears inside the stored JSON.
func likePattern(text string, inJSON bool) string {
	if inJSON {
		if encoded, err := json.Marshal(text); err == nil {
			text = string(encoded[1 : len(encoded)-1])
		}
	}
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(text)) + "%"
}

// SearchConversations calls visit with every conversation whose title or raw
// messages contain all terms, newest first. Stored messages also hold encoded
// images, so a match here is only a candidate for the caller to confirm.
func (r *Repository) SearchConversations(ctx context.Context, ownerID string, terms []string, visit func(Conversation)) error {
	db := r.db.WithContext(ctx).Model(&Conversation{}).Select("id", "title", "type", "folder_id", "updated_at", "messages").Where("owner_id = ?", ownerID)
	for _, term := range terms {
		db = db.Where("(LOWER(title) LIKE ? ESCAPE '!' OR LOWER(messages) LIKE ? ESCAPE '!')", likePattern(term, false), likePattern(term, true))
	}
	rows, err := db.Order("updated_at DESC").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item Conversation
		if err := r.db.ScanRows(rows, &item); err != nil {
			return err
		}
		visit(item)
	}
	return rows.Err()
}

// ConversationsMention reports whether any of the owner's conversations still
// link to an asset.
func (r *Repository) ConversationsMention(ctx context.Context, ownerID, assetID string) (bool, error) {
	var found []int64
	err := r.db.WithContext(ctx).Model(&Conversation{}).Where("owner_id = ? AND messages LIKE ?", ownerID, "%/assets/"+assetID+"%").Limit(1).Pluck("id", &found).Error
	return len(found) > 0, err
}
