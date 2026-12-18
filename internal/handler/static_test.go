package handler

import (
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
