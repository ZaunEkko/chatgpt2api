package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/google/uuid"
)

var ErrUnauthorized = errors.New("密钥无效或已失效，请重新登录")

type Identity struct {
	External      []string
	DailyAudio    int
	DailyChats    int
	DailyImages   int
	MaxParallel   int
	ID            string
	Name          string
	Role          string
	Plans         []string
	Routes        []string
	AllowedModels []string
	keyHash       string
	epoch         int64
}

type AuthService struct {
	repo     *repository.Repository
	adminKey string
}

func NewAuthService(repo *repository.Repository, adminKey string) *AuthService {
	return &AuthService{repo: repo, adminKey: adminKey}
}

func HashKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(digest[:])
}

func KeyIdentity(item repository.APIKey) Identity {
	return Identity{External: ExternalScopes(item), DailyAudio: item.DailyAudio, DailyChats: item.DailyChats, DailyImages: item.DailyImages, MaxParallel: item.MaxParallel, ID: item.ID, Name: item.Name, Role: item.Role, Plans: strings.Split(item.Plan, ","), Routes: strings.Split(item.Route, ","), AllowedModels: item.AllowedModels, keyHash: item.Key, epoch: item.LinkEpoch}
}

func (s *AuthService) Authenticate(ctx context.Context, authorization string, touch bool) (Identity, error) {
	scheme, key, ok := strings.Cut(authorization, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") || key == "" {
		return Identity{}, ErrUnauthorized
	}
	if subtle.ConstantTimeCompare([]byte(key), []byte(s.adminKey)) == 1 {
		return Identity{ID: "admin", Name: "管理员", Role: "admin", Routes: []string{"web"}}, nil
	}
	item, err := s.repo.APIKeyByValue(ctx, HashKey(key))
	if errors.Is(err, repository.ErrNotFound) {
		return Identity{}, ErrUnauthorized
	}
	if err != nil {
		return Identity{}, err
	}
	if touch {
		if err := s.repo.TouchAPIKey(ctx, item.ID, time.Now().UTC()); err != nil {
			return Identity{}, err
		}
	}
	return KeyIdentity(item), nil
}

func (s *AuthService) List(ctx context.Context) ([]repository.APIKey, error) {
	return s.repo.APIKeys(ctx, "user")
}

func (s *AuthService) Create(ctx context.Context, name string, key string, plan []string, route []string, models []string, limits KeyLimits) (repository.APIKey, error) {
	if key == "" {
		return repository.APIKey{}, errors.New("请输入新的专用密钥")
	}
	if key == s.adminKey {
		return repository.APIKey{}, errors.New("这个密钥和管理员密钥冲突了，请换一个新的密钥")
	}
	exists, err := s.repo.APIKeyExists(ctx, HashKey(key), "")
	if err != nil {
		return repository.APIKey{}, err
	}
	if exists {
		return repository.APIKey{}, errors.New("这个专用密钥已经存在，请换一个新的密钥")
	}
	name, err = s.availableName(ctx, name, "")
	if err != nil {
		return repository.APIKey{}, err
	}
	item := repository.APIKey{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Name: name, Role: "user", Key: HashKey(key), AllowedModels: models, Plan: strings.Join(plan, ","), Route: strings.Join(route, ","), Enabled: true, CreatedAt: time.Now().UTC()}
	setLimits(&item, limits)
	return item, s.repo.SaveAPIKey(ctx, item)
}

func (s *AuthService) Update(ctx context.Context, id string, name *string, enabled *bool, key *string, plan []string, route []string, models []string, limits KeyLimits) (repository.APIKey, error) {
	item, err := s.repo.APIKeyByID(ctx, id)
	if err != nil {
		return repository.APIKey{}, err
	}
	if item.Role != "user" {
		return repository.APIKey{}, repository.ErrNotFound
	}
	if name != nil {
		item.Name, err = s.availableName(ctx, *name, id)
		if err != nil {
			return repository.APIKey{}, err
		}
	}
	if key != nil {
		if *key == "" || *key == s.adminKey {
			return repository.APIKey{}, errors.New("请输入与管理员密钥不同的新密钥")
		}
		exists, err := s.repo.APIKeyExists(ctx, HashKey(*key), id)
		if err != nil {
			return repository.APIKey{}, err
		}
		if exists {
			return repository.APIKey{}, errors.New("这个专用密钥已经存在，请换一个新的密钥")
		}
		item.Key = HashKey(*key)
		item.LinkEpoch++
	}
	if enabled != nil {
		if !*enabled && item.Enabled {
			item.LinkEpoch++
		}
		item.Enabled = *enabled
	}
	if len(plan) > 0 {
		item.Plan = strings.Join(plan, ",")
	}
	if len(route) > 0 {
		item.Route = strings.Join(route, ",")
	}
	if models != nil {
		item.AllowedModels = models
	}
	setLimits(&item, limits)
	err = s.repo.SaveAPIKey(ctx, item)
	return item, err
}

type KeyLimits struct {
	External    []string `json:"external" binding:"omitempty,dive,oneof=chat image audio"`
	DailyAudio  *int     `json:"daily_audio" binding:"omitempty,min=0,max=1000000"`
	DailyChats  *int     `json:"daily_chats" binding:"omitempty,min=0,max=1000000"`
	DailyImages *int     `json:"daily_images" binding:"omitempty,min=0,max=1000000"`
	MaxParallel *int     `json:"max_parallel" binding:"omitempty,min=0,max=1000"`
}

func ExternalScopes(item repository.APIKey) []string {
	if item.External == nil {
		return []string{"image", "audio"}
	}
	return item.External
}
func (id Identity) MayCall(scope string) bool {
	return id.Role == "admin" || slices.Contains(id.External, scope)
}
func setLimits(item *repository.APIKey, limits KeyLimits) {
	if limits.DailyImages != nil {
		item.DailyImages = *limits.DailyImages
	}
	if limits.DailyAudio != nil {
		item.DailyAudio = *limits.DailyAudio
	}
	if limits.DailyChats != nil {
		item.DailyChats = *limits.DailyChats
	}
	if limits.MaxParallel != nil {
		item.MaxParallel = *limits.MaxParallel
	}
	if limits.External != nil {
		item.External = limits.External
	}
}

func (s *AuthService) Delete(ctx context.Context, id string) error {
	item, err := s.repo.APIKeyByID(ctx, id)
	if err != nil {
		return err
	}
	if item.Role != "user" {
		return repository.ErrNotFound
	}
	err = s.repo.DeleteAPIKey(ctx, id)
	return err
}

func (s *AuthService) availableName(ctx context.Context, name string, excludeID string) (string, error) {
	if name != "" {
		exists, err := s.repo.APIKeyNameExists(ctx, name, "user", excludeID)
		if err != nil {
			return "", err
		}
		if exists {
			return "", errors.New("这个名称已经在使用中了，换一个更容易区分的名称吧")
		}
		return name, nil
	}
	name = "普通用户"
	for suffix := 2; ; suffix++ {
		exists, err := s.repo.APIKeyNameExists(ctx, name, "user", excludeID)
		if err != nil || !exists {
			return name, err
		}
		name = "普通用户 " + strconv.Itoa(suffix)
	}
}
