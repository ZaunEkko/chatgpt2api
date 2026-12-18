package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/studio-b12/gowebdav"
)

// Calls use a single settings snapshot so a concurrent settings edit cannot
// direct an upload and its database record to different buckets.
type imageRemote struct {
	cfg config.ImageStorage
	s3  *minio.Client
	dav *gowebdav.Client
}

func newImageRemote(cfg config.ImageStorage) (*imageRemote, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	r := &imageRemote{cfg: cfg}
	switch cfg.Remote() {
	case "s3":
		u, err := url.Parse(cfg.S3Endpoint)
		if err != nil {
			return nil, config.ErrStorage
		}
		lookup := minio.BucketLookupAuto
		if cfg.S3PathStyle {
			lookup = minio.BucketLookupPath
		}
		client, err := minio.New(u.Host, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
			Secure: u.Scheme == "https", Region: cfg.S3Region, BucketLookup: lookup, MaxRetries: 2,
		})
		if err != nil {
			return nil, fmt.Errorf("%w：无法初始化 S3 客户端", config.ErrStorage)
		}
		r.s3 = client
	case "webdav":
		r.dav = gowebdav.NewClient(cfg.WebDAVURL, cfg.WebDAVUsername, cfg.WebDAVPassword)
		r.dav.SetTimeout(60 * time.Second)
	default:
		return nil, errors.New("请先选择远程图片存储")
	}
	return r, nil
}

func storageName(item repository.File) string {
	switch {
	case item.S3Key != "" && item.WebDAV:
		if item.Local {
			return "local+webdav+s3"
		}
		return "webdav+s3"
	case item.S3Key != "":
		if item.Local {
			return "s3_both"
		}
		return "s3"
	case item.WebDAV:
		if item.Local {
			return "both"
		}
		return "webdav"
	}
	return "local"
}

func (r *imageRemote) put(ctx context.Context, item *repository.File, data []byte) error {
	if r.s3 != nil {
		key := path.Join(strings.Trim(r.cfg.S3Prefix, "/"), item.Path)
		timed, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		_, err := r.s3.PutObject(timed, r.cfg.S3Bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: ContentType(item.Path), DisableMultipart: true})
		if err != nil {
			return storageError("写入", err)
		}
		item.S3Key, item.S3Bucket, item.S3Endpoint = key, r.cfg.S3Bucket, r.cfg.S3Endpoint
	} else {
		key := path.Join(r.cfg.WebDAVRootPath, item.Path)
		dir := path.Dir(key)
		if dir != "." && dir != "/" {
			if err := r.dav.MkdirAll(dir, 0755); err != nil {
				return errors.New("WebDAV 创建目录失败")
			}
		}
		if err := r.dav.Write(key, data, 0644); err != nil {
			return errors.New("WebDAV 写入失败，请检查地址和权限")
		}
		item.WebDAV = true
		item.RemoteURL = strings.TrimSuffix(r.cfg.WebDAVURL, "/") + "/" + key
	}
	item.Storage = storageName(*item)
	return nil
}

func storageError(action string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	switch minio.ToErrorResponse(err).Code {
	case "NoSuchBucket":
		return errors.New("S3 存储桶不存在，请检查桶名和区域")
	case "NoSuchKey":
		return repository.ErrNotFound
	case "InvalidAccessKeyId", "SignatureDoesNotMatch", "AccessDenied":
		return fmt.Errorf("S3 %s被拒绝，请检查凭据、区域和桶权限", action)
	}
	return fmt.Errorf("S3 %s失败，请检查服务地址、桶和网络", action)
}

// Changing the default only affects future writes. Keep using each original
// object key, and never send credentials to an endpoint taken from a file row.
func storedRemote(cfg config.ImageStorage, item repository.File, kind string) (*imageRemote, error) {
	cfg.Enabled = true
	cfg.Mode = kind
	if kind == "s3" {
		if strings.TrimRight(cfg.S3Endpoint, "/") != strings.TrimRight(item.S3Endpoint, "/") || item.S3Bucket == "" || item.S3Key == "" {
			return nil, errors.New("此图片的 S3 服务地址与当前配置不一致")
		}
		cfg.S3Bucket = item.S3Bucket
	}
	return newImageRemote(cfg)
}

func (r *imageRemote) get(ctx context.Context, item repository.File) ([]byte, error) {
	if r.s3 == nil {
		return r.dav.Read(path.Join(r.cfg.WebDAVRootPath, item.Path))
	}
	timed, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	obj, err := r.s3.GetObject(timed, item.S3Bucket, item.S3Key, minio.GetObjectOptions{})
	if err != nil {
		return nil, storageError("读取", err)
	}
	defer obj.Close()
	data, err := io.ReadAll(io.LimitReader(obj, item.Size+1))
	if err != nil {
		return nil, storageError("读取", err)
	}
	if int64(len(data)) != item.Size {
		return nil, errors.New("S3 对象大小不匹配")
	}
	return data, nil
}

func (r *imageRemote) remove(ctx context.Context, item repository.File) error {
	if r.s3 == nil {
		if err := r.dav.Remove(path.Join(r.cfg.WebDAVRootPath, item.Path)); err != nil && !gowebdav.IsErrNotFound(err) {
			return errors.New("WebDAV 删除失败")
		}
		return nil
	}
	timed, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := r.s3.RemoveObject(timed, item.S3Bucket, item.S3Key, minio.RemoveObjectOptions{}); err != nil {
		return storageError("删除", err)
	}
	return nil
}

func (s *ImageService) TestStorage(ctx context.Context, patch map[string]any) error {
	cfg, err := s.config.ImageStorageSettings().Merge(patch)
	if err != nil {
		return err
	}
	remote, err := newImageRemote(cfg)
	if err != nil {
		return err
	}
	sample := []byte("chatgpt2api storage test\n")
	item := repository.File{Path: ".chatgpt2api-test-" + uuid.NewString() + ".txt", Size: int64(len(sample))}
	if err = remote.put(ctx, &item, sample); err != nil {
		return err
	}
	data, readErr := remote.get(ctx, item)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err = remote.remove(cleanup, item); err != nil {
		return err
	}
	if readErr != nil || !bytes.Equal(data, sample) {
		return errors.New("存储测试未能读回正确内容，请检查读取权限")
	}
	return nil
}
