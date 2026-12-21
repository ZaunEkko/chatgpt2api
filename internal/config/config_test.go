package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateBind(t *testing.T) {
	for _, value := range []string{"127.0.0.1", "0.0.0.0", "::1", "::", "fe80::1%eth0", "localhost"} {
		if err := validateBind(value); err != nil {
			t.Errorf("validateBind(%q) = %v", value, err)
		}
	}
	for _, value := range []string{"127.0.0.1:8080", "localhost:3000", "[::1]", "1.2.3.4/24", "127.0.0.1 192.168.1.1"} {
		if err := validateBind(value); err == nil {
			t.Errorf("validateBind(%q) = nil, want error", value)
		}
	}
}

func TestLoadBind(t *testing.T) {
	t.Setenv("CHATGPT2API_AUTH_KEY", "test-key")
	t.Setenv("PORT", "3999")
	path := filepath.Join(t.TempDir(), "config.yaml")

	t.Setenv("BIND_ADDR", " 127.0.0.1 ")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bind != "127.0.0.1" || cfg.Port != "3999" {
		t.Fatalf("Bind = %q, Port = %q", cfg.Bind, cfg.Port)
	}

	t.Setenv("BIND_ADDR", "127.0.0.1:8080")
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "PORT") {
		t.Fatalf("Load error = %v, want hint about PORT", err)
	}
}

func TestLandingPageIsOptIn(t *testing.T) {
	t.Setenv("CHATGPT2API_AUTH_KEY", "test-admin")
	file := filepath.Join(t.TempDir(), "config.yaml")
	cfg, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Landing() || cfg.Public()["landing_page"] != false {
		t.Fatal("a new deployment must open on the login form")
	}
	if result, err := cfg.Update(map[string]any{"landing_page": true}); err != nil || result["landing_page"] != true || !cfg.Landing() {
		t.Fatal("landing page not enabled", err, result["landing_page"])
	}
	reloaded, err := Load(file)
	if err != nil || !reloaded.Landing() {
		t.Fatal("landing page setting not saved", err)
	}
}
