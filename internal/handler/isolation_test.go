package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/ZaunEkko/chatgpt2api/internal/update"
	"github.com/gin-gonic/gin"
)

func TestFreshInstallAndUserIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	const adminKey = "local-test-admin"
	t.Setenv("CHATGPT2API_AUTH_KEY", adminKey)
	t.Setenv("CHATGPT2API_BASE_URL", "")
	t.Setenv("DATABASE_URL", "")
	cfg, err := config.Load("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := repository.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx := t.Context()
	r := gin.New()
	auth := service.NewAuthService(repo, cfg.APIKey)
	identity := Identity(auth)
	api := r.Group("/api", identity)
	admin := r.Group("/api", identity, Admin)
	v1 := r.Group("/v1", identity)
	NewAuthHandler(auth, "1.0.0").RegisterRoutes(admin)
	RegisterUpdates(admin, update.New("updates", "1.0.0"), func() { t.Fatal("unexpected restart") })
	images := service.NewImageService(repo, cfg)
	NewImageHandler(images).RegisterAssets(r, api, auth)
	NewConversationHandler(service.NewConversationService(repo)).RegisterRoutes(api)
	accounts := service.NewAccountService(repo, nil)
	catalog := service.NewCatalogService(accounts, nil, cfg)
	NewCatalogHandler(catalog, cfg).RegisterRoutes(v1)
	logs := service.NewLogService(repo)
	ai := service.NewAIService(accounts, catalog, images, logs, nil, cfg)
	NewAIHandler(ai, logs).RegisterRoutes(v1)
	NewAudioHandler(service.NewAudioService(accounts, logs, nil, cfg), logs).RegisterRoutes(v1)
	NewTaskHandler(service.NewTaskService(repo, ai, cfg)).RegisterRoutes(api)

	call := func(method, path, key, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	create := func(body string) (string, string) {
		t.Helper()
		var result struct {
			Key  string
			Item APIKeyResponse
		}
		s := call("POST", "/api/auth/users", adminKey, body, 200)
		if json.Unmarshal([]byte(s), &result) != nil || result.Key == "" || result.Item.ID == "" {
			t.Fatal("no key")
		}
		stored, err := repo.APIKeyByID(ctx, result.Item.ID)
		if err != nil || stored.Key != service.HashKey(result.Key) {
			t.Fatal("expected hashed key")
		}
		return result.Key, result.Item.ID
	}
	a, id := create(`{"name":"a","allowed_models":["gpt-image-2","text-a"]}`)
	b, _ := create(`{"name":"b"}`)
	if strings.Contains(call("GET", "/api/auth/users", adminKey, "", 200), a) {
		t.Fatal("raw key exposed")
	}
	if !strings.Contains(call("GET", "/v1/models", a, "", 200), `"data":[]`) {
		t.Fatal("nonempty fresh pool")
	}
	call("GET", "/api/updates", a, "", 403)
	call("POST", "/api/updates/restart", b, `{"version":"2.0.0"}`, 403)
	call("POST", "/api/auth/users", b, `{}`, 403)
	call("POST", "/v1/images/generations", b, `{"prompt":"test"}`, 403)
	call("POST", "/v1/images/edits", a, `{"model":"codex-gpt-image-2","image_url":"https://example.invalid/test.png"}`, 403)
	call("POST", "/api/tasks/image-generation", a, `{"model":"plus-codex-gpt-image-2","prompt":"test"}`, 403)
	call("POST", "/v1/audio/speech", a, `{"input":"test"}`, 403)
	call("POST", "/v1/messages", a, `{"model":"gpt-image-2"}`, 403)
	call("POST", "/v1/chat/completions", a, `{"model":"text-b","messages":[]}`, 403)
	call("POST", "/v1/responses", a, `{"model":"text-a","tools":[{"type":"image_generation","model":"gpt-image-2.6"}]}`, 403)
	call("POST", "/v1/responses", a, `{"model":"text-a","tool_choice":{"type":"image_generation","model":"gpt-image-2.6"}}`, 403)
	var conv struct{ ID int64 }
	raw := call("POST", "/api/conversations", a, `{"title":"mine","type":"chat","model":"text-a","messages":[]}`, 200)
	if json.Unmarshal([]byte(raw), &conv) != nil || conv.ID == 0 {
		t.Fatal("no conversation")
	}
	path := fmt.Sprintf("/api/conversations/%d", conv.ID)
	call("GET", path, b, "", 404)
	call("GET", path, a, "", 200)

	stored, err := images.SaveOwned(ctx, []byte("image bytes"), "http://localhost", service.Identity{ID: id, Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(stored.URL)
	if err != nil {
		t.Fatal(err)
	}
	if call("GET", parsed.RequestURI(), "", "", 200) != "image bytes" {
		t.Fatal("incorrect signed image")
	}
	call("GET", parsed.Path, "", "", 401)
	call("GET", parsed.Path, a, "", 200)
	call("GET", parsed.RequestURI(), b, "", 404)
	call("GET", "/images/"+stored.Rel, b, "", 404)
	call("GET", parsed.RequestURI()+"0", "", "", 403)
	call("POST", "/api"+parsed.Path+"/link", b, "", 404)
	call("DELETE", "/api"+parsed.Path+"/links", a, "", 200)
	call("GET", parsed.RequestURI(), "", "", 403)
	var renewed struct{ URL string }
	raw = call("POST", "/api"+parsed.Path+"/link", a, `{"ttl_seconds":60}`, 200)
	if json.Unmarshal([]byte(raw), &renewed) != nil || renewed.URL == "" {
		t.Fatal("renew failed")
	}
	call("GET", renewed.URL, "", "", 200)
	call("POST", "/api/auth/users/"+id, adminKey, `{"allowed_models":[]}`, 200)
	call("POST", "/v1/images/generations", a, `{"model":"gpt-image-2","prompt":"test"}`, 403)
	call("POST", "/api/auth/users/"+id, adminKey, `{"enabled":false}`, 200)
	call("GET", renewed.URL, "", "", 403)
	call("GET", parsed.Path, a, "", 401)
	call("POST", "/api/auth/users/"+id, adminKey, `{"enabled":true}`, 200)
	call("GET", renewed.URL, "", "", 403)
}
