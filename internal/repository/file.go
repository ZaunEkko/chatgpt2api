package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

type File struct {
	OwnerID     string `gorm:"size:32;not null;default:admin"`
	AssetID     string `gorm:"size:32;index"`
	LinkEpoch   int64  `gorm:"not null;default:0"`
	ID          int64  `gorm:"primaryKey"`
	Path        string `gorm:"type:text;not null;uniqueIndex"`
	Kind        string `gorm:"size:32;not null;index"`
	Name        string `gorm:"size:255;not null"`
	Date        string `gorm:"size:10;not null;index"`
	Size        int64  `gorm:"not null"`
	ContentType string `gorm:"size:128;not null"`
	Storage     string `gorm:"size:16;not null"`
	Local       bool   `gorm:"not null"`
	S3Key       string `gorm:"column:s3_key;type:text"`
	S3Bucket    string `gorm:"column:s3_bucket;type:text"`
	S3Endpoint  string `gorm:"column:s3_endpoint;type:text"`
	WebDAV      bool   `gorm:"not null"`
	RemoteURL   string `gorm:"type:text;not null"`
	Width       *int
	Height      *int
	CreatedAt   string `gorm:"size:32;not null;index"`
}

func (File) TableName() string { return "files" }

func (r *Repository) Files(ctx context.Context, kind string) ([]File, error) {
	db := r.db.WithContext(ctx).Order("created_at DESC")
	if kind != "" {
		db = db.Where("kind = ?", kind)
	}
	var items []File
	err := db.Find(&items).Error
	return items, err
}

func (r *Repository) OwnedFiles(ctx context.Context, ownerID, kind string) ([]File, error) {
	var items []File
	err := r.db.WithContext(ctx).Where("owner_id = ? AND kind = ?", ownerID, kind).Find(&items).Error
	return items, err
}

func (r *Repository) File(ctx context.Context, path string) (File, error) {
	var item File
	if err := r.db.WithContext(ctx).Where("path = ?", path).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return File{}, ErrNotFound
		}
		return File{}, err
	}
	return item, nil
}

func (r *Repository) SaveFile(ctx context.Context, item File) error {
	return r.db.WithContext(ctx).Where("path = ?", item.Path).Assign(item).FirstOrCreate(&item).Error
}

func (r *Repository) DeleteFile(ctx context.Context, path string) error {
	return r.db.WithContext(ctx).Where("path = ?", path).Delete(&File{}).Error
}

func (r *Repository) Asset(ctx context.Context, id string) (File, error) {
	var f File
	if id == "" {
		return f, ErrNotFound
	}
	// Looking for a file that is not stored yet is normal; Find, unlike First,
	// does not log that as a database error.
	result := r.db.WithContext(ctx).Where("asset_id = ?", id).Limit(1).Find(&f)
	if result.Error == nil && result.RowsAffected == 0 {
		return f, ErrNotFound
	}
	return f, result.Error
}
func (r *Repository) RevokeLinks(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Model(&File{}).Where("asset_id = ?", id).UpdateColumn("link_epoch", gorm.Expr("link_epoch + 1")).Error
}
