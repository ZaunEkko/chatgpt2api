package handler

import (
	"encoding/json"
	"path/filepath"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestUpgradeChangesAssetURL(t *testing.T) {
	var previous string
	for _, js := range []string{"old", "new"} {
		app := gin.New()
		app.NoRoute(Static(fstest.MapFS{
			"index.html":                 {Data: []byte(`<script src="/static/index-` + js + `.js"></script>`)},
			"static/index-" + js + ".js": {Data: []byte(js)},
		}))
		get := func(path string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			return w
		}
		page := get("/chat")
		url := strings.Split(page.Body.String(), `"`)[1]
		if page.Header().Get("Cache-Control") != "no-store" || previous == url || !strings.HasPrefix(url, "/static/") || get(url).Body.String() != js {
			t.Fatal(js, url)
		}
		if get(url).Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || get("/assets/abc").Code != 404 || get("/api/nope").Code != 404 {
			t.Fatal("unsafe fallback")
		}
		if previous != "" && get(previous).Code != 404 {
			t.Fatal("served new script under old hash")
		}
		previous = url
	}
}

func TestSiteTellsVisitorsWhetherToShowLanding(t *testing.T) {
	t.Setenv("CHATGPT2API_AUTH_KEY", "test-admin")
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	app := gin.New()
	NewSystemHandler(cfg, nil, nil, nil).RegisterVersion(app)
	read := func() map[string]any {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/site", nil))
		var body map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		return body
	}
	if read()["landing_page"] != false {
		t.Fatal("landing page must be off by default")
	}
	if _, err := cfg.Update(map[string]any{"landing_page": true}); err != nil {
		t.Fatal(err)
	}
	body := read()
	if body["landing_page"] != true || len(body) != 2 {
		t.Fatal("site must expose only the landing flag and version", body)
	}
}
