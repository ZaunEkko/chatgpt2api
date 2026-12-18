package config

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageStorageSettingsKeepCredentialsPrivate(t *testing.T) {
	t.Setenv("CHATGPT2API_AUTH_KEY", "test-admin")
	file := filepath.Join(t.TempDir(), "config.yaml")
	cfg, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ImageStorageSettings().Local() || cfg.ImageStorageSettings().Remote() != "" {
		t.Fatal("not local by default")
	}
	access, secret := "sample-access", "sample-secret"
	result, err := cfg.Update(map[string]any{"image_storage": map[string]any{
		"enabled": true, "mode": "s3", "s3_endpoint": "https://storage.example.test",
		"s3_bucket": "test-bucket", "s3_access_key": access, "s3_secret_key": secret,
	}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), access) || strings.Contains(string(raw), secret) {
		t.Fatal("storage credential exposed")
	}
	settings := result["image_storage"].(map[string]any)
	settings["s3_endpoint"] = "https://new.example.test"
	if _, err = cfg.Update(map[string]any{"image_storage": settings}); !errors.Is(err, ErrStorage) {
		t.Fatal("reused credentials on another endpoint")
	}
	settings["s3_endpoint"] = "https://storage.example.test"
	settings["s3_secret_key"] = ""
	settings["mode"] = "local"
	settings["enabled"] = false
	if _, err = cfg.Update(map[string]any{"image_storage": settings}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	s := loaded.ImageStorageSettings()
	if !s.Local() || s.S3AccessKey != access || s.S3SecretKey != secret {
		t.Fatal("switching back to local discarded credentials")
	}
}
