package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/minio/minio-go/v7/pkg/s3utils"
	"gopkg.in/yaml.v3"
)

var ErrStorage = errors.New("图片存储配置无效")

func (c *Config) ImageStorageSettings() ImageStorage {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Image.Storage
}

func (s ImageStorage) Remote() string {
	if s.Enabled {
		switch s.Mode {
		case "s3", "s3_both":
			return "s3"
		case "webdav", "both":
			return "webdav"
		}
	}
	return ""
}

func (s ImageStorage) Local() bool {
	return !s.Enabled || (s.Mode != "s3" && s.Mode != "webdav")
}

// Use the same validated settings for a connection test and a save.
// Never substitute saved credentials when testing a different endpoint.
func (s ImageStorage) Merge(patch map[string]any) (ImageStorage, error) {
	next := s
	raw, err := yaml.Marshal(patch)
	if err != nil || yaml.Unmarshal(raw, &next) != nil {
		return s, ErrStorage
	}
	next.S3Endpoint = strings.TrimRight(strings.TrimSpace(next.S3Endpoint), "/")
	next.S3Bucket = strings.TrimSpace(next.S3Bucket)
	next.S3Region = strings.TrimSpace(next.S3Region)
	next.S3Prefix = strings.Trim(strings.TrimSpace(next.S3Prefix), "/")
	if next.S3Region == "" {
		next.S3Region = "us-east-1"
	}
	if next.S3AccessKey == "" {
		next.S3AccessKey = s.S3AccessKey
	}
	if next.S3SecretKey == "" {
		next.S3SecretKey = s.S3SecretKey
	}
	if next.WebDAVPassword == "" {
		next.WebDAVPassword = s.WebDAVPassword
	}
	if next.S3Endpoint != strings.TrimRight(s.S3Endpoint, "/") && s.S3SecretKey != "" {
		if secret, _ := patch["s3_secret_key"].(string); secret == "" {
			return s, fmt.Errorf("%w：更换 S3 服务地址时请重新填写 Secret Key", ErrStorage)
		}
	}
	if next.WebDAVURL != s.WebDAVURL && s.WebDAVPassword != "" {
		if password, _ := patch["webdav_password"].(string); password == "" {
			return s, fmt.Errorf("%w：更换 WebDAV 地址时请重新填写密码", ErrStorage)
		}
	}
	return next, next.Validate()
}

func (s ImageStorage) Validate() error {
	if !s.Enabled || s.Mode == "local" {
		return nil
	}
	if s.Remote() == "" {
		return ErrStorage
	}
	endpoint := s.WebDAVURL
	if s.Remote() == "s3" {
		endpoint = s.S3Endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w：请填写包含 http:// 或 https:// 的服务地址", ErrStorage)
	}
	if s.Remote() == "s3" {
		if strings.Trim(u.Path, "/") != "" || s3utils.CheckValidBucketNameStrict(s.S3Bucket) != nil {
			return fmt.Errorf("%w：请分开填写 S3 服务地址和有效的桶名", ErrStorage)
		}
		if s.S3AccessKey == "" || s.S3SecretKey == "" {
			return fmt.Errorf("%w：请填写 Access Key 和 Secret Key", ErrStorage)
		}
		for _, segment := range strings.Split(s.S3Prefix, "/") {
			if segment == ".." || segment == "." || strings.ContainsAny(segment, "\\\r\n") {
				return fmt.Errorf("%w：S3 路径前缀无效", ErrStorage)
			}
		}
	}
	return nil
}
