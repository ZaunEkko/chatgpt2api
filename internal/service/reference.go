package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

// Reference images uploaded through the API are kept next to the generated
// ones, but in their own folder and kind so they never show up in the gallery.
const (
	referenceKind = "reference"
	referenceRoot = "references"
)

func isReference(rel string) bool {
	return strings.HasPrefix(filepath.ToSlash(rel), referenceRoot+"/")
}

// SaveReference stores an uploaded image for its owner and returns the asset
// ID. The ID comes from the content, so a batch that sends the same reference
// with every request keeps a single copy.
func (s *ImageService) SaveReference(ctx context.Context, data []byte, ownerID string) (string, error) {
	format := ImageFormat(data)
	if format == "" || ownerID == "" {
		return "", errors.New("unsupported reference image")
	}
	hash := sha256.New()
	hash.Write([]byte(ownerID + "\n"))
	hash.Write(data)
	id := hex.EncodeToString(hash.Sum(nil)[:16])
	ext, contentType := imageFileType(format)
	rel := referenceRoot + "/" + id[:2] + "/" + id + ext
	now := time.Now()
	if file, err := s.repo.Asset(ctx, id); err == nil {
		if file.WebDAV || file.S3Key != "" {
			return id, nil
		}
		// Retention goes by file time: using an image again keeps it longer.
		if path, err := s.LocalPath(rel); err == nil && os.Chtimes(path, now, now) == nil {
			return id, nil
		}
	}
	settings := s.config.ImageStorageSettings()
	if err := settings.Validate(); err != nil {
		return "", err
	}
	width, height := imageSize(data)
	item := repository.File{OwnerID: ownerID, AssetID: id, Path: rel, Kind: referenceKind, Name: filepath.Base(rel), Date: now.Format("2006-01-02"), Size: int64(len(data)), ContentType: contentType, Storage: "local", Local: settings.Local(), Width: width, Height: height, CreatedAt: now.Format("2006-01-02 15:04:05")}
	return id, s.store(ctx, settings, &item, data, func() error { return s.repo.SaveFile(ctx, item) })
}
