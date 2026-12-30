package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/disintegration/imaging"
)

type ImageService struct {
	repo   *repository.Repository
	config *config.Config
	root   string
	mu     sync.Mutex
}

type StoredImage struct {
	AssetID string
	Rel     string
	URL     string
	Storage string
	Size    int64
}

func NewImageService(repo *repository.Repository, config *config.Config) *ImageService {
	return &ImageService{repo: repo, config: config, root: filepath.Join("data", "images")}
}

func (s *ImageService) SaveOwned(ctx context.Context, data []byte, baseURL string, owner Identity) (StoredImage, error) {
	return s.saveGenerated(ctx, data, baseURL, owner, "")
}

func (s *ImageService) saveGenerated(ctx context.Context, data []byte, baseURL string, owner Identity, day string) (StoredImage, error) {
	if owner.ID == "" {
		return StoredImage{}, ErrUnauthorized
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	id := hex.EncodeToString(nonce[:])
	now := time.Now()
	ext, contentType := imageFileType(ImageFormat(data))
	rel := filepath.ToSlash(filepath.Join(now.Format("2006"), now.Format("01"), now.Format("02"), id+ext))
	settings := s.config.ImageStorageSettings()
	if err := settings.Validate(); err != nil {
		return StoredImage{}, err
	}
	width, height := imageSize(data)
	item := repository.File{OwnerID: owner.ID, AssetID: id, Path: rel, Kind: "image", Name: filepath.Base(rel), Date: now.Format("2006-01-02"), Size: int64(len(data)), ContentType: contentType, Storage: "local", Local: settings.Local(), Width: width, Height: height, CreatedAt: now.Format("2006-01-02 15:04:05")}
	link, err := s.Link(ctx, item, baseURL, 3600)
	if err != nil {
		return StoredImage{}, err
	}
	if err = s.store(ctx, settings, &item, data, func() error { return s.repo.SaveGeneratedFile(ctx, item, day) }); err != nil {
		return StoredImage{}, err
	}
	return StoredImage{AssetID: id, Rel: rel, URL: link, Storage: item.Storage, Size: item.Size}, nil
}

// store writes the bytes to the configured places, then calls save to record
// them. Nothing is left behind when a step fails.
func (s *ImageService) store(ctx context.Context, settings config.ImageStorage, item *repository.File, data []byte, save func() error) error {
	var remote *imageRemote
	var err error
	if settings.Remote() != "" {
		remote, err = newImageRemote(settings)
		if err != nil {
			return err
		}
		if err = remote.put(ctx, item, data); err != nil {
			return err
		}
	}
	// Only publish a new file after both storage writes succeed.
	persisted := false
	defer func() {
		if !persisted && remote != nil {
			_ = remote.remove(context.WithoutCancel(ctx), *item)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if item.Local {
		path, err := s.path(item.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	if err = save(); err != nil {
		if item.Local {
			if path, pathErr := s.path(item.Path); pathErr == nil {
				os.Remove(path)
			}
		}
		return err
	}
	persisted = true
	return nil
}

func (s *ImageService) Bytes(ctx context.Context, rel string) ([]byte, error) {
	path, err := s.path(rel)
	if err != nil {
		return nil, err
	}
	if data, err := os.ReadFile(path); err == nil {
		return data, nil
	}
	item, err := s.repo.File(ctx, rel)
	if err != nil {
		return nil, err
	}
	cfg := s.config.ImageStorageSettings()
	if item.S3Key != "" {
		remote, err := storedRemote(cfg, item, "s3")
		if err == nil {
			if data, getErr := remote.get(ctx, item); getErr == nil {
				return data, nil
			} else {
				err = getErr
			}
		}
		if !item.WebDAV {
			return nil, err
		}
	}
	if !item.WebDAV {
		return nil, repository.ErrNotFound
	}
	remote, err := storedRemote(cfg, item, "webdav")
	if err != nil {
		return nil, err
	}
	return remote.get(ctx, item)
}

func (s *ImageService) Thumbnail(ctx context.Context, rel string) (string, error) {
	target, err := s.thumbnailPath(rel)
	if err != nil {
		return "", err
	}
	sourcePath, localErr := s.LocalPath(rel)
	if targetInfo, err := os.Stat(target); err == nil {
		if localErr != nil {
			return target, nil
		}
		if sourceInfo, err := os.Stat(sourcePath); err == nil && !targetInfo.ModTime().Before(sourceInfo.ModTime()) {
			return target, nil
		}
	}
	var source image.Image
	if localErr == nil {
		source, err = imaging.Open(sourcePath)
	} else {
		var data []byte
		data, err = s.Bytes(ctx, rel)
		if err == nil {
			source, err = imaging.Decode(bytes.NewReader(data))
		}
	}
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return "", err
	}
	if err := imaging.Save(imaging.Thumbnail(source, 320, 320, imaging.Lanczos), target); err != nil {
		return "", err
	}
	return target, nil
}
func (s *ImageService) LocalPath(rel string) (string, error) {
	path, err := s.path(rel)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", repository.ErrNotFound
	}
	return path, nil
}

func (s *ImageService) List(ctx context.Context, baseURL string, query string, startDate string, endDate string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.repo.Files(ctx, "image")
	if err != nil {
		return nil, err
	}
	indexed := map[string]repository.File{}
	for _, item := range items {
		if isImagePath(item.Path) {
			indexed[item.Path] = item
		}
	}
	local, err := s.localImages()
	if err != nil {
		return nil, err
	}
	for _, file := range local {
		if isReference(file.rel) {
			continue
		}
		if _, ok := indexed[file.rel]; ok {
			continue
		}
		item := localFile(file.rel, file.path, file.info)
		if err := s.repo.SaveFile(ctx, item); err != nil {
			return nil, err
		}
		indexed[file.rel] = item
	}
	items = items[:0]
	for rel, item := range indexed {
		_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(rel)))
		hasLocal := err == nil
		if !hasLocal && !item.WebDAV && item.S3Key == "" {
			if err := s.repo.DeleteFile(ctx, rel); err != nil {
				return nil, err
			}
			delete(indexed, rel)
			continue
		}
		wasLocal := item.Local
		item.Local = hasLocal
		storage := storageName(item)
		if wasLocal != hasLocal || item.Storage != storage {
			item.Storage = storage
			if err := s.repo.SaveFile(ctx, item); err != nil {
				return nil, err
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt > items[j].CreatedAt })
	result := []map[string]any{}
	apiBase := s.config.BaseURL
	if apiBase == "" {
		apiBase = baseURL
	}

	for _, item := range items {
		if query != "" && !strings.Contains(item.Name, query) || startDate != "" && item.Date < startDate || endDate != "" && item.Date > endDate {
			continue
		}
		imageURL := strings.TrimSuffix(apiBase, "/") + "/images/" + item.Path

		result = append(result, map[string]any{"rel": item.Path, "path": item.Path, "kind": item.Kind, "name": item.Name, "date": item.Date, "size": item.Size, "content_type": item.ContentType, "storage": item.Storage, "local": item.Local, "webdav": item.WebDAV, "s3": item.S3Key != "", "remote_url": item.RemoteURL, "width": item.Width, "height": item.Height, "created_at": item.CreatedAt, "url": imageURL, "thumbnail_url": strings.TrimSuffix(apiBase, "/") + "/image-thumbnails/" + item.Path})
	}
	return result, nil
}

func (s *ImageService) Delete(ctx context.Context, rel string) (bool, error) {
	path, err := s.path(rel)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, err := s.repo.File(ctx, rel)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return false, err
	}
	removed := false
	cfg := s.config.ImageStorageSettings()
	for _, kind := range []string{"s3", "webdav"} {
		if (kind == "s3" && item.S3Key == "") || (kind == "webdav" && !item.WebDAV) {
			continue
		}
		remote, err := storedRemote(cfg, item, kind)
		if err != nil {
			return false, err
		}
		if err = remote.remove(ctx, item); err != nil {
			return false, err
		}
		removed = true
	}
	if err := os.Remove(path); err == nil {
		removed = true
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := s.repo.DeleteFile(ctx, rel); err != nil {
		return removed, err
	}
	if thumbnail, err := s.thumbnailPath(rel); err == nil {
		os.Remove(thumbnail)
	}
	return removed, nil
}

func (s *ImageService) DeleteMatching(ctx context.Context, paths []string, query string, startDate string, endDate string, all bool) (int, error) {
	if all {
		items, err := s.List(ctx, "", query, startDate, endDate)
		if err != nil {
			return 0, err
		}
		paths = paths[:0]
		for _, item := range items {
			paths = append(paths, item["path"].(string))
		}
	}
	removed := 0
	for _, path := range paths {
		ok, err := s.Delete(ctx, path)
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}

func (s *ImageService) Zip(ctx context.Context, paths []string, output io.Writer) error {
	writer := zip.NewWriter(output)
	added := 0
	names := map[string]int{}
	for _, path := range paths {
		data, err := s.Bytes(ctx, path)
		if err != nil {
			continue
		}
		name := filepath.Base(path)
		names[name]++
		if names[name] > 1 {
			ext := filepath.Ext(name)
			name = strings.TrimSuffix(name, ext) + "_" + strconv.Itoa(names[name]) + ext
		}
		entry, _ := writer.Create(name)
		entry.Write(data)
		added++
	}
	if added == 0 {
		return repository.ErrNotFound
	}
	return writer.Close()
}

func (s *ImageService) Sync(ctx context.Context) (map[string]int, error) {
	cfg := s.config.ImageStorageSettings()
	remote, err := newImageRemote(cfg)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.repo.Files(ctx, "image")
	if err != nil {
		return nil, err
	}
	indexed := map[string]repository.File{}
	for _, item := range items {
		if isImagePath(item.Path) {
			indexed[item.Path] = item
		}
	}
	local, err := s.localImages()
	if err != nil {
		return nil, err
	}
	uploaded, skipped, failed := 0, 0, 0
	for _, file := range local {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isReference(file.rel) {
			continue
		}
		item, exists := indexed[file.rel]
		if (remote.s3 != nil && item.S3Key != "") || (remote.dav != nil && item.WebDAV) {
			skipped++
			continue
		}
		data, err := os.ReadFile(file.path)
		if err != nil {
			failed++
			continue
		}
		if !exists {
			item = localFile(file.rel, file.path, file.info)
		}
		item.Local = true
		if remote.s3 != nil {
			item.Size = int64(len(data))
		}
		if err = remote.put(ctx, &item, data); err != nil {
			failed++
			continue
		}
		if err := s.repo.SaveFile(ctx, item); err != nil {
			failed++
			continue
		}
		uploaded++
	}
	return map[string]int{"uploaded": uploaded, "skipped": skipped, "failed": failed}, nil
}

func (s *ImageService) Stats() (map[string]any, error) {
	os.MkdirAll(s.root, 0755)
	total, free, err := diskUsage(s.root)
	if err != nil {
		return nil, err
	}
	var count, size int64
	filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && !strings.HasSuffix(info.Name(), "_thumbnail.png") {
			count++
			size += info.Size()
		}
		return nil
	})
	return map[string]any{"disk_total_mb": total / 1024 / 1024, "disk_used_mb": (total - free) / 1024 / 1024, "disk_free_mb": free / 1024 / 1024, "image_count": count, "image_size_mb": size / 1024 / 1024, "image_size_bytes": size}, nil
}

func (s *ImageService) Compress() (map[string]int64, error) {
	paths := []string{}
	filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Ext(path) == ".png" && !strings.HasSuffix(info.Name(), "_thumbnail.png") {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	var saved, count int64
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		source, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		buffer := bytes.NewBuffer(nil)
		encoder := png.Encoder{CompressionLevel: png.BestCompression}
		if encoder.Encode(buffer, source) == nil && buffer.Len() < len(data) {
			os.WriteFile(path, buffer.Bytes(), 0644)
			saved += int64(len(data) - buffer.Len())
			count++
		}
	}
	return map[string]int64{"compressed": count, "saved_bytes": saved, "saved_mb": saved / 1024 / 1024}, nil
}

func (s *ImageService) Cleanup(ctx context.Context, targetMB int64, dryRun bool) (map[string]any, error) {
	stats, err := s.Stats()
	if err != nil {
		return nil, err
	}
	free := int64(stats["disk_free_mb"].(uint64))
	items, err := s.localImages()
	if err != nil {
		return nil, err
	}
	// localImages already skips thumbnails and non-image files, and the
	// directory only holds generated images and API reference images, so
	// every format can be freed.
	sort.Slice(items, func(i, j int) bool { return items[i].info.ModTime().Before(items[j].info.ModTime()) })
	removed, freed := 0, int64(0)
	for _, item := range items {
		if free+freed/1024/1024 >= targetMB {
			break
		}
		if !dryRun {
			if thumbnail, err := s.thumbnailPath(item.rel); err == nil {
				os.Remove(thumbnail)
			}
			if err := os.Remove(item.path); err != nil {
				continue
			}
		}
		freed += item.info.Size()
		removed++
	}
	if !dryRun {
		s.cleanupEmptyDirs()
	}
	return map[string]any{"removed": removed, "freed_mb": freed / 1024 / 1024, "target_free_mb": targetMB, "current_free_mb": free + freed/1024/1024, "done": free+freed/1024/1024 >= targetMB, "dry_run": dryRun}, nil
}
func (s *ImageService) CleanupExpired(ctx context.Context) error {
	days := s.config.RetentionDays()
	if days <= 0 {
		return nil
	}
	if err := os.MkdirAll(s.root, 0755); err != nil {
		return err
	}
	cutoffTime := time.Now().AddDate(0, 0, -days)
	err := filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err == nil && !info.IsDir() && info.ModTime().Before(cutoffTime) {
			return os.Remove(path)
		}
		return nil
	})
	if err == nil {
		filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(info.Name(), "_thumbnail.png") {
				return nil
			}
			stem := strings.TrimSuffix(path, "_thumbnail.png")
			for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
				if _, err := os.Stat(stem + ext); err == nil {
					return nil
				}
			}
			return os.Remove(path)
		})
		s.cleanupEmptyDirs()
	}
	return err
}

func (s *ImageService) path(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", repository.ErrNotFound
	}
	root, _ := filepath.Abs(s.root)
	path, _ := filepath.Abs(filepath.Join(root, filepath.FromSlash(rel)))
	if path != root && !strings.HasPrefix(path, root+string(os.PathSeparator)) {
		return "", repository.ErrNotFound
	}
	return path, nil
}

type localImage struct {
	path string
	rel  string
	info os.FileInfo
}

func (s *ImageService) localImages() ([]localImage, error) {
	if err := os.MkdirAll(s.root, 0755); err != nil {
		return nil, err
	}
	items := []localImage{}
	err := filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			rel, _ := filepath.Rel(s.root, path)
			if isImagePath(rel) {
				items = append(items, localImage{path: path, rel: filepath.ToSlash(rel), info: info})
			}
		}
		return nil
	})
	return items, err
}
func (s *ImageService) thumbnailPath(rel string) (string, error) {
	path, err := s.path(rel)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(path, filepath.Ext(path)) + "_thumbnail.png", nil
}
func (s *ImageService) cleanupEmptyDirs() {
	dirs := []string{}
	filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() && path != s.root {
			dirs = append(dirs, path)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		os.Remove(dir)
	}
}
func localFile(rel string, path string, info os.FileInfo) repository.File {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	date := info.ModTime().Format("2006-01-02")
	if len(parts) >= 4 {
		date = strings.Join(parts[:3], "-")
	}
	var width, height *int
	if file, err := os.Open(path); err == nil {
		if value, _, err := image.DecodeConfig(file); err == nil {
			width, height = &value.Width, &value.Height
		}
		file.Close()
	}
	return repository.File{Path: filepath.ToSlash(rel), Kind: "image", Name: filepath.Base(rel), Date: date, Size: info.Size(), Storage: "local", Local: true, Width: width, Height: height, CreatedAt: info.ModTime().Format("2006-01-02 15:04:05")}
}
func isImagePath(path string) bool {
	name := filepath.Base(path)
	if strings.HasSuffix(name, "_thumbnail.png") {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}
func imageSize(data []byte) (*int, *int) {
	value, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil
	}
	return &value.Width, &value.Height
}

func ContentType(path string) string {
	value := mime.TypeByExtension(filepath.Ext(path))
	if value == "" {
		return "application/octet-stream"
	}
	return value
}
