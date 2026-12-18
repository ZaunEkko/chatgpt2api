package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ImageDay survives removal of images and request logs. The single server
// clears unfinished reservations at startup, just like queued tasks.
type ImageDay struct {
	OwnerID      string `gorm:"size:32;primaryKey"`
	Day          string `gorm:"size:10;primaryKey"`
	Used         int
	Reserved     int
	Chats        int
	Audio        int
	ChatPending  int
	AudioPending int
}

var ErrDailyLimit = errors.New("今日剩余图片额度不足，请减少张数或明天再试")

func (r *Repository) ImageDay(ctx context.Context, owner, day string) (ImageDay, error) {
	var item ImageDay
	err := r.db.WithContext(ctx).Where("owner_id=? AND day=?", owner, day).Limit(1).Find(&item).Error
	return item, err
}

func (r *Repository) ReserveImages(ctx context.Context, owner, day string, n, limit int) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ImageDay{OwnerID: owner, Day: day}).Error; err != nil {
			return err
		}
		q := tx.Model(&ImageDay{}).Where("owner_id=? AND day=?", owner, day)
		if limit > 0 {
			q = q.Where("used+reserved+? <= ?", n, limit)
		}
		res := q.UpdateColumn("reserved", gorm.Expr("reserved+?", n))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDailyLimit
		}
		return nil
	})
}
func (r *Repository) ReleaseImages(ctx context.Context, owner, day string, n int) error {
	return r.db.WithContext(ctx).Model(&ImageDay{}).Where("owner_id=? AND day=? AND reserved>=?", owner, day, n).UpdateColumn("reserved", gorm.Expr("reserved-?", n)).Error
}
func (r *Repository) ResetImageReservations(ctx context.Context) error {
	return r.db.WithContext(ctx).Model(&ImageDay{}).Where("reserved > 0 OR chat_pending > 0 OR audio_pending > 0").Updates(map[string]any{"reserved": 0, "chat_pending": 0, "audio_pending": 0}).Error
}
func (r *Repository) SaveGeneratedFile(ctx context.Context, item File, day string) error {
	if day == "" {
		return r.SaveFile(ctx, item)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		res := tx.Model(&ImageDay{}).Where("owner_id=? AND day=? AND reserved > 0", item.OwnerID, day).Updates(map[string]any{"used": gorm.Expr("used+1"), "reserved": gorm.Expr("reserved-1")})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDailyLimit
		}
		return nil
	})
}

var ErrCallLimit = errors.New("今日调用次数已用完，请明天再试")

func callColumns(audio bool) (string, string) {
	if audio {
		return "audio", "audio_pending"
	}
	return "chats", "chat_pending"
}
func (r *Repository) ReserveCall(ctx context.Context, owner, day string, audio bool, limit int) error {
	used, pending := callColumns(audio)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ImageDay{OwnerID: owner, Day: day}).Error; err != nil {
			return err
		}
		q := tx.Model(&ImageDay{}).Where("owner_id=? AND day=?", owner, day)
		if limit > 0 {
			q = q.Where(used+"+"+pending+" < ?", limit)
		}
		res := q.UpdateColumn(pending, gorm.Expr(pending+"+1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrCallLimit
		}
		return nil
	})
}
func (r *Repository) FinishCall(ctx context.Context, owner, day string, audio, success bool) error {
	used, pending := callColumns(audio)
	values := map[string]any{pending: gorm.Expr(pending + "-1")}
	if success {
		values[used] = gorm.Expr(used + "+1")
	}
	return r.db.WithContext(ctx).Model(&ImageDay{}).Where("owner_id=? AND day=? AND "+pending+">0", owner, day).Updates(values).Error
}
