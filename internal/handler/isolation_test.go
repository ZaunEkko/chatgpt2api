package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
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
	api := r.Group("/api", identity, Studio(auth))
	admin := r.Group("/api", identity, Admin)
	v1 := r.Group("/v1", identity, PublicAPI)
	NewAuthHandler(auth, "1.0.0").RegisterLogin(r)
	NewAuthHandler(auth, "1.0.0").RegisterRoutes(admin)
	RegisterUpdates(admin, update.New("updates", "1.0.0"), func() { t.Fatal("unexpected restart") })
	images := service.NewImageService(repo, cfg)
	NewImageHandler(images).RegisterAssets(r, r.Group("/api", identity, PublicAPI), auth)
	history := service.NewConversationService(repo, images)
	NewConversationHandler(history).RegisterRoutes(api)
	accounts := service.NewAccountService(repo, nil)
	catalog := service.NewCatalogService(accounts, nil, cfg)
	cat := NewCatalogHandler(catalog, cfg)
	cat.RegisterRoutes(v1)
	logs := service.NewLogService(repo)
	ai := service.NewAIService(accounts, catalog, images, logs, nil, cfg)
	ah := NewAIHandler(ai, logs, history)
	ah.RegisterRoutes(v1)
	audio := NewAudioHandler(service.NewAudioService(accounts, logs, nil, cfg), logs)
	audio.RegisterRoutes(v1)
	RegisterStudio(api, cat, ah, audio)
	cookies := map[string]*http.Cookie{}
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
		if cookies[key] != nil {
			req.AddCookie(cookies[key])
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, w.Code, want, w.Body.String())
		}
		if path == "/auth/login" && want == 200 {
			cookies[key] = w.Result().Cookies()[0]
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
	a, id := create(`{"name":"a","external":["image"],"allowed_models":["gpt-image-2","text-a"]}`)
	b, _ := create(`{"name":"b","daily_images":6,"max_parallel":2}`)
	call("POST", "/api/studio/responses", a, `{}`, 401)
	for _, key := range []string{a, b} {
		call("POST", "/auth/login", key, "", 200)
	}
	// A key with every category switched on but no text grant cannot
	// use the chat-compatible routes, even for an image request.
	imageOnly, _ := create(`{"name":"images only","external":["image","audio","chat"],"allowed_models":["gpt-image-2","gpt-tts","gpt-transcribe"]}`)
	for _, endpoint := range []string{"chat/completions", "responses", "messages"} {
		response := call("POST", "/v1/"+endpoint, imageOnly, `{"model":"gpt-image-2","input":"draw"}`, 403)
		if !strings.Contains(response, "当前密钥未开放") {
			t.Fatal("expected route denial before model resolution")
		}
	}
	own := cookies[a]
	cookies[a] = cookies[b]
	call("GET", "/api/studio/models", a, "", 401)
	cookies[a] = own
	call("GET", "/api/studio/models", a, "", 200)
	if !strings.Contains(call("GET", "/api/studio/usage", b, "", 200), `"daily_images":6`) {
		t.Fatal("quota missing")
	}
	for _, path := range []string{"responses", "audio/speech", "audio/transcriptions", "chat/completions", "messages"} {
		call("POST", "/v1/"+path, a, `{"model":"text-a"}`, 403)
	}
	// Web scopes are granted independently. External scope changes must
	// apply to the existing login and survive explicit removal of all scopes.
	if !strings.Contains(call("GET", "/api/studio/usage", b, "", 200), `"external":["image","audio"]`) {
		t.Fatal("unexpected initial scopes")
	}
	call("POST", "/api/auth/users/"+id, adminKey, `{"external":[],"daily_chats":1,"daily_audio":1}`, 200)
	if !strings.Contains(call("GET", "/api/studio/usage", a, "", 200), `"external":[]`) {
		t.Fatal("all disabled was reset")
	}
	call("POST", "/v1/images/generations", a, "", 403)
	call("POST", "/api/auth/users/"+id, adminKey, `{"external":["chat"]}`, 200)
	call("POST", "/v1/images/generations", a, "", 403)
	call("POST", "/v1/responses", a, `{"model":"gpt-image-2","input":"no"}`, 403)
	call("POST", "/v1/responses", a, `{"tools":[{"type":"image_generation"}]}`, 403)
	call("POST", "/v1/responses", a, "not json", 400)
	call("POST", "/v1/audio/speech", a, "", 403)
	call("POST", "/api/auth/users/"+id, adminKey, `{"external":["image"]}`, 200)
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
	call("POST", "/api/tasks/image-edit", a, `{"model":"missing"}`, 403)
	call("POST", "/api/studio/responses", a, `{"model":"missing","input":"test"}`, 403)
	if len(logs.Active()) != 0 {
		t.Fatal("rejected request stuck in monitor")
	}
	entries, _, err := logs.List(ctx, "", "", 1, 3)
	if err != nil || len(entries) != 3 {
		t.Fatal("rejected requests missing from logs", err)
	}
	for _, entry := range entries {
		if entry.Status != "failed" || entry.Detail["key_id"] != id {
			t.Fatal("missing failure or identity")
		}
	}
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
	var box struct{ ID int64 }
	if json.Unmarshal([]byte(call("POST", "/api/conversation-folders", a, `{"name":"art"}`, 200)), &box) != nil || box.ID == 0 {
		t.Fatal("no folder")
	}
	call("POST", "/api/conversation-folders", a, `{"name":"art"}`, 409)
	call("POST", "/api/conversation-folders", a, `{"name":" "}`, 422)
	folderPath := fmt.Sprintf("/api/conversation-folders/%d", box.ID)
	call("PATCH", folderPath, b, `{"name":"theirs"}`, 404)
	call("PATCH", folderPath, a, `{"name":"works"}`, 200)
	move := fmt.Sprintf(`{"ids":[%d],"folder_id":%d}`, conv.ID, box.ID)
	call("POST", "/api/conversations/move", b, move, 404)
	call("POST", "/api/conversations/move", a, `{"ids":[]}`, 422)
	call("POST", "/api/conversations/move", a, move, 200)
	if raw := call("GET", "/api/conversations?q=mine", a, "", 200); !strings.Contains(raw, fmt.Sprintf(`"folder_id":%d`, box.ID)) {
		t.Fatal("search should report the folder", raw)
	}
	if call("GET", "/api/conversations?q=mine", b, "", 200) != "[]" || call("GET", "/api/conversation-folders", b, "", 200) != "[]" {
		t.Fatal("history leaked to another user")
	}
	call("DELETE", folderPath, b, "", 404)
	call("DELETE", folderPath, a, "", 200)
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
	call("POST", "/api/auth/users/"+id, adminKey, `{"external":[]}`, 200)
	call("POST", "/api"+parsed.Path+"/link", a, "", 403)
	call("POST", "/api/auth/users/"+id, adminKey, `{"external":["image"]}`, 200)
	delete(cookies, a)
	call("DELETE", "/api"+parsed.Path+"/links", a, "", 200)
	cookies[a] = own
	call("GET", parsed.RequestURI(), "", "", 403)
	if err := history.RecordAPIImages(ctx, id, service.ImageRequest{Count: 3, Prompt: "my art", Model: "gpt-image-2"}, []service.ImageResult{{AssetID: stored.AssetID, URL: stored.URL, B64: "do-not-store"}, {Index: 2, AssetID: "last"}}, nil); err != nil {
		t.Fatal(err)
	}
	var list []struct{ ID int64 }
	if json.Unmarshal([]byte(call("GET", "/api/conversations?type=image", a, "", 200)), &list) != nil || len(list) != 1 {
		t.Fatal("API history missing")
	}
	entry := fmt.Sprintf("/api/conversations/%d", list[0].ID)
	detail := call("GET", entry, a, "", 200)
	if !strings.Contains(detail, parsed.Path) || strings.Contains(detail, "sig=") || strings.Contains(detail, "do-not-store") {
		t.Fatal("invalid reference")
	}
	call("GET", parsed.Path, a, "", 200)
	var record struct {
		Messages []struct{ Content json.RawMessage }
	}
	var parts []struct {
		Type  string
		Index int
	}
	if json.Unmarshal([]byte(detail), &record) != nil || len(record.Messages) != 2 || json.Unmarshal(record.Messages[1].Content, &parts) != nil || len(parts) != 3 || parts[0].Type != "image_url" || parts[1].Type != "image_task" || parts[1].Index != 2 || parts[2].Type != "image_url" {
		t.Fatal("partial batch lost or reordered images")
	}
	call("GET", entry, b, "", 404)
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
	call("GET", "/api/studio/models", a, "", 401)
	call("GET", renewed.URL, "", "", 403)
}
