package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

const repositoryURL = "https://api.github.com/repos/ZaunEkko/chatgpt2api/releases"
const maxSize = 180 << 20

type Release struct {
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Notes   string `json:"notes,omitempty"`
	Asset   int64  `json:"-"`
	Size    int64  `json:"-"`
}
type Manager struct {
	Dir        string
	Current    string
	Client     *http.Client
	mu         sync.Mutex
	restarting bool
	checkMu    sync.Mutex
	cached     Release
	cachedErr  error
	expires    time.Time
	retryAt    time.Time
}

func New(dir, current string) *Manager {
	return &Manager{Dir: dir, Current: current, Client: &http.Client{Timeout: 2 * time.Minute}}
}

func assetName() string {
	name := "chatgpt2api-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func (m *Manager) fetch(ctx context.Context, path, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repositoryURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, errors.New("暂时无法连接更新服务，请稍后重试")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		if resp.StatusCode == 404 {
			return nil, errors.New("暂无可获取的发布版本")
		}
		if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
			reset, _ := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
			retry := time.Unix(reset, 0)
			if !retry.After(time.Now()) || time.Until(retry) > time.Hour {
				retry = time.Now().Add(time.Minute)
			}
			return nil, &rateLimit{retry}
		}
		return nil, fmt.Errorf("更新服务暂不可用（HTTP %d），请稍后重试", resp.StatusCode)
	}
	return resp, nil
}

type rateLimit struct{ until time.Time }

// RetryAt reports the same deadline that Latest enforces for manual checks.
func RetryAt(err error) time.Time {
	var limited *rateLimit
	if errors.As(err, &limited) {
		return limited.until
	}
	return time.Time{}
}

func (e *rateLimit) Error() string {
	return "检查更新过于频繁，请稍后重试"
}

// Browser tabs share automatic checks. Manual checks bypass the cache except
// during a rate limit. Staging always rechecks the selected version.
func (m *Manager) Latest(ctx context.Context, force bool) (Release, error) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()
	now := time.Now()
	if now.Before(m.retryAt) || (!force && now.Before(m.expires)) {
		return m.cached, m.cachedErr
	}
	release, err := m.check(ctx)
	if ctx.Err() == nil {
		m.cached, m.cachedErr = release, err
		m.expires = now.Add(15 * time.Minute)
		if until := RetryAt(err); !until.IsZero() {
			m.retryAt = until
			m.expires = until
		} else if err != nil {
			m.expires = now.Add(time.Minute)
		}
	}
	return release, err
}

func (m *Manager) check(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := m.fetch(ctx, "?per_page=50", "application/vnd.github+json")
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	var releases []struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
		Body       string
		Assets     []struct {
			Name, Digest string
			ID           int64
			Size         int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil {
		return Release{}, errors.New("无法解析发布信息")
	}
	var selected Release
	for _, r := range releases {
		if r.Draft || !semver.IsValid(r.Tag) || semver.Canonical(r.Tag) != r.Tag {
			continue
		}
		if (r.Prerelease || semver.Prerelease(r.Tag) != "") && semver.Prerelease("v"+m.Current) == "" {
			continue
		}
		if selected.Version != "" && semver.Compare(r.Tag, "v"+selected.Version) <= 0 {
			continue
		}
		selected = Release{Version: strings.TrimPrefix(r.Tag, "v"), Notes: r.Body}
		for _, asset := range r.Assets {
			if asset.Name == assetName() && asset.ID > 0 && asset.Size > 0 && asset.Size <= maxSize && strings.HasPrefix(asset.Digest, "sha256:") {
				selected.Asset = asset.ID
				selected.Size = asset.Size
				selected.Digest = strings.TrimPrefix(asset.Digest, "sha256:")
			}
		}
	}
	return selected, nil
}

func (m *Manager) IsNewer(version string) bool {
	return semver.IsValid("v"+m.Current) && semver.Compare("v"+version, "v"+m.Current) > 0
}

func (m *Manager) Stage(ctx context.Context, version string) (Release, error) {
	if !m.mu.TryLock() {
		return Release{}, errors.New("更新操作进行中")
	}
	defer m.mu.Unlock()
	if m.restarting {
		return Release{}, errors.New("服务正在重启")
	}
	r, err := m.Latest(ctx, true)
	if err != nil {
		return Release{}, err
	}
	if r.Version != version || !m.IsNewer(version) {
		return Release{}, errors.New("可更新版本已变化，请重新检查")
	}
	if r.Asset == 0 || !validDigest(r.Digest) {
		return Release{}, errors.New("发布缺少当前平台程序或 SHA-256 校验值")
	}
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		return Release{}, err
	}
	resp, err := m.fetch(ctx, "/assets/"+strconv.FormatInt(r.Asset, 10), "application/octet-stream")
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	f, err := os.CreateTemp(m.Dir, "download-")
	if err != nil {
		return Release{}, err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, maxSize+1))
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return Release{}, err
	}
	if size != r.Size || size > maxSize || hex.EncodeToString(hash.Sum(nil)) != r.Digest {
		return Release{}, errors.New("更新包完整性校验失败")
	}
	if err := os.Chmod(f.Name(), 0700); err != nil {
		return Release{}, err
	}
	if err := os.Rename(f.Name(), m.binary(r)); err != nil {
		return Release{}, err
	}
	return r, m.save("pending", r)
}

func validDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size
}
func (m *Manager) binary(r Release) string {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	return filepath.Join(m.Dir, r.Digest+ext)
}
func (m *Manager) save(slot string, r Release) error {
	f, err := os.CreateTemp(m.Dir, "state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(r)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(m.Dir, slot+".json"))
}
func (m *Manager) read(slot string) (Release, error) {
	raw, err := os.ReadFile(filepath.Join(m.Dir, slot+".json"))
	if err != nil {
		return Release{}, err
	}
	var r Release
	if json.Unmarshal(raw, &r) != nil || !validDigest(r.Digest) || !semver.IsValid("v"+r.Version) {
		return Release{}, errors.New("更新记录无效")
	}
	return r, nil
}
func (m *Manager) verify(r Release) error {
	f, err := os.Open(m.binary(r))
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != r.Digest {
		return errors.New("更新包已损坏，请重新下载")
	}
	return nil
}
func (m *Manager) Pending() string {
	if r, err := m.read("pending"); err == nil && m.IsNewer(r.Version) && m.verify(r) == nil {
		return r.Version
	}
	return ""
}
func (m *Manager) ReserveRestart(version string) error {
	if !m.mu.TryLock() {
		return errors.New("正在下载更新")
	}
	defer m.mu.Unlock()
	r, err := m.read("pending")
	if m.restarting || err != nil || !m.IsNewer(version) || r.Version != version {
		return errors.New("请先下载对应版本")
	}
	if err = m.verify(r); err != nil {
		return err
	}
	m.restarting = true
	return nil
}

func (m *Manager) Available(r Release) bool {
	return m.IsNewer(r.Version) && r.Asset > 0 && validDigest(r.Digest)
}
