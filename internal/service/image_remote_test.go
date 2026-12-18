package service

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"golang.org/x/net/webdav"
)

func TestRemoteImageStillReadableAfterStorageSwitch(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	repo, err := repository.Open("sqlite:///data/remote.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	data := []byte("stored picture")
	var deleted, allowDelete atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || !strings.HasPrefix(r.URL.Path, "/studio-bucket/old/") {
			t.Error("unsigned request or wrong object path")
			http.Error(w, "invalid", 400)
			return
		}
		w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", "\"fixture\"")
		switch r.Method {
		case "PUT":
			_, _ = io.Copy(io.Discard, r.Body)
		case "GET":
			w.Write(data)
		case "DELETE":
			if !allowDelete.Load() {
				http.Error(w, "denied", http.StatusForbidden)
				return
			}
			deleted.Store(true)
			w.WriteHeader(204)
		default:
			t.Error("unexpected request", r.Method)
			http.Error(w, "invalid", 400)
		}
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.Image.Storage = config.ImageStorage{Enabled: true, Mode: "s3_both", S3Endpoint: server.URL, S3Bucket: "studio-bucket", S3Region: "us-east-1", S3Prefix: "old", S3AccessKey: "test-access", S3SecretKey: "test-secret"}
	svc := NewImageService(repo, cfg)
	img, err := svc.SaveOwned(ctx, data, "https://app.example.test", Identity{ID: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(img.URL, "studio-bucket") || !strings.HasPrefix(img.URL, "https://app.example.test/assets/") {
		t.Fatal("raw object URL exposed")
	}
	cfg.Image.Storage.Enabled = false
	cfg.Image.Storage.Mode = "local"
	cfg.Image.Storage.S3Prefix = "new"
	cfg.Image.Storage.S3Bucket = "another-bucket"
	local, err := svc.LocalPath(img.Rel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Delete(ctx, img.Rel); err == nil {
		t.Fatal("ignored remote delete error")
	}
	if err = os.Remove(local); err != nil {
		t.Fatal("removed local copy after remote failure", err)
	}
	list, err := svc.List(ctx, "", "", "", "")
	if err != nil || len(list) != 1 || list[0]["storage"] != "s3" {
		t.Fatal("lost remote record", err)
	}
	if actual, err := svc.Bytes(ctx, img.Rel); err != nil || !bytes.Equal(actual, data) {
		t.Fatal("failed to read original object", err)
	}
	allowDelete.Store(true)
	if _, err := svc.Delete(ctx, img.Rel); err != nil || !deleted.Load() {
		t.Fatal("remote delete failed", err)
	}
}

func TestWebDAVStorageCompatibility(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	repo, err := repository.Open("sqlite:///data/dav.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	server := httptest.NewServer(&webdav.Handler{FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()})
	defer server.Close()
	cfg := &config.Config{}
	cfg.Image.Storage = config.ImageStorage{Enabled: true, Mode: "webdav", WebDAVURL: server.URL, WebDAVRootPath: "images"}
	svc := NewImageService(repo, cfg)
	if err = svc.TestStorage(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"webdav", "both"} {
		cfg.Image.Storage.Enabled = true
		cfg.Image.Storage.Mode = mode
		img, err := svc.SaveOwned(ctx, []byte("DAV original"), "http://localhost", Identity{ID: "admin"})
		if err != nil {
			t.Fatal(err)
		}
		if img.Storage != mode {
			t.Fatal("wrong remote mode", img.Storage)
		}
		if mode == "both" {
			local, err := svc.LocalPath(img.Rel)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(local); err != nil {
				t.Fatal(err)
			}
		}
		cfg.Image.Storage.Enabled = false
		cfg.Image.Storage.Mode = "local"
		if got, err := svc.Bytes(ctx, img.Rel); err != nil || string(got) != "DAV original" {
			t.Fatal("failed to read old WebDAV image", err)
		}
		if ok, err := svc.Delete(ctx, img.Rel); err != nil || !ok {
			t.Fatal("failed deletion", err)
		}
	}
}
