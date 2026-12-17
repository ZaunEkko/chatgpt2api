package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
)

func (s *ImageService) Asset(ctx context.Context, id string, viewer Identity) (repository.File, error) {
	file, err := s.repo.Asset(ctx, id)
	if err != nil || (viewer.Role != "admin" && (viewer.ID == "" || viewer.ID != file.OwnerID)) {
		return repository.File{}, repository.ErrNotFound
	}
	return file, nil
}
func (s *ImageService) signature(ctx context.Context, file repository.File, expires int64) (string, error) {
	var epoch int64
	if file.OwnerID != "admin" {
		owner, err := s.repo.APIKeyByID(ctx, file.OwnerID)
		if err != nil || !owner.Enabled {
			return "", repository.ErrNotFound
		}
		epoch = owner.LinkEpoch
	}
	mac := hmac.New(sha256.New, []byte(s.config.APIKey))
	fmt.Fprintf(mac, "asset/v1\n%s\n%s\n%d\n%d\n%d", file.AssetID, file.OwnerID, file.LinkEpoch, epoch, expires)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *ImageService) Link(ctx context.Context, file repository.File, base string, ttl int) (string, error) {
	if s.config.BaseURL != "" {
		base = s.config.BaseURL
	}
	expires := time.Now().Unix() + int64(ttl)
	sig, err := s.signature(ctx, file, expires)
	if err != nil {
		return "", err
	}
	q := url.Values{"expires": {strconv.FormatInt(expires, 10)}, "sig": {sig}}
	return strings.TrimRight(base, "/") + "/assets/" + file.AssetID + "?" + q.Encode(), nil
}

func (s *ImageService) OpenLink(ctx context.Context, id string, q url.Values) (repository.File, error) {
	expires, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	if err != nil || expires <= time.Now().Unix() {
		return repository.File{}, ErrUnauthorized
	}
	file, err := s.repo.Asset(ctx, id)
	if err != nil {
		return repository.File{}, err
	}
	expected, err := s.signature(ctx, file, expires)
	if err != nil || !hmac.Equal([]byte(q.Get("sig")), []byte(expected)) {
		return repository.File{}, ErrUnauthorized
	}
	return file, nil
}

func (s *ImageService) Revoke(ctx context.Context, file repository.File) error {
	return s.repo.RevokeLinks(ctx, file.AssetID)
}
