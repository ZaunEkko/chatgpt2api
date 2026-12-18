package service

import (
	"bytes"
	"os"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

// Opt-in, isolated integration check against a local MinIO test server.
func TestMinIOStorage(t *testing.T) {
	port := os.Getenv("TEST_MINIO_PORT")
	if port == "" {
		t.Skip("requires local MinIO")
	}
	data, err := os.ReadFile("../../web/brand.png")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	ctx := t.Context()
	repo, err := repository.Open("sqlite:///images.db")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if err := repo.SaveAPIKey(ctx, repository.APIKey{ID: "owner", Role: "user", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	svc := NewImageService(repo, cfg)
	save := func() StoredImage {
		t.Helper()
		img, err := svc.SaveOwned(ctx, data, "http://localhost", Identity{ID: "owner"})
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	original := save()
	bucket := "studio-" + uuid.NewString()
	cfg.Image.Storage = config.ImageStorage{
		Enabled: true, Mode: "s3_both", S3Endpoint: "http://127.0.0.1:" + port,
		S3Bucket: bucket, S3Region: "us-east-1", S3Prefix: "images", S3PathStyle: true,
		S3AccessKey: os.Getenv("TEST_MINIO_ACCESS"), S3SecretKey: os.Getenv("TEST_MINIO_SECRET"),
	}
	remote, err := newImageRemote(cfg.Image.Storage)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.s3.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := remote.s3.RemoveBucket(ctx, bucket); err != nil {
			t.Error("expected empty bucket", err)
		}
	}()
	if err := svc.TestStorage(ctx, nil); err != nil {
		t.Fatal(err)
	}
	both := save()
	for _, want := range []int{1, 0} {
		result, err := svc.Sync(ctx)
		if err != nil || result["uploaded"] != want || result["failed"] != 0 {
			t.Fatal(result, err)
		}
	}
	cfg.Image.Storage.Mode = "s3"
	only := save()
	if _, err := svc.LocalPath(only.Rel); err == nil {
		t.Fatal("remote-only image duplicated locally")
	}
	for _, img := range []StoredImage{original, both, only} {
		if img.Rel != only.Rel {
			path, err := svc.LocalPath(img.Rel)
			if err != nil || os.Remove(path) != nil {
				t.Fatal("missing local copy", err)
			}
		}
		if got, err := svc.Bytes(ctx, img.Rel); err != nil || !bytes.Equal(data, got) {
			t.Fatal("remote content mismatch", err)
		}
		if _, err := svc.Thumbnail(ctx, img.Rel); err != nil {
			t.Fatal(err)
		}
		if ok, err := svc.Delete(ctx, img.Rel); err != nil || !ok {
			t.Fatal("delete", err)
		}
	}
}
