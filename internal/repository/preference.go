package repository

import (
	"context"
	"log"

	"gorm.io/gorm/clause"
)

// Keep the last successful studio choice independent of conversation history.
type ModelPreference struct {
	OwnerID string `gorm:"size:255;primaryKey"`
	Kind    string `gorm:"size:16;primaryKey"`
	Model   string `gorm:"size:255;not null"`
}

func (r *Repository) RememberModel(ctx context.Context, owner, kind, model string) {
	if owner == "" || model == "" {
		return
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_id"}, {Name: "kind"}},
		DoUpdates: clause.AssignmentColumns([]string{"model"}),
	}).Create(&ModelPreference{OwnerID: owner, Kind: kind, Model: model}).Error
	// A preference failure must not turn a completed request into a retry.
	if err != nil {
		log.Printf("save studio preference: %T", err)
	}
}

func (r *Repository) RecentModels(ctx context.Context, owner string) (map[string]string, error) {
	var rows []ModelPreference
	if err := r.db.WithContext(ctx).Where("owner_id = ?", owner).Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Kind] = row.Model
	}
	return result, nil
}
