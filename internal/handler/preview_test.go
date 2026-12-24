package handler

import (
	"bytes"
	"image"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

func TestPrivatePreviews(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CHATGPT2API_AUTH_KEY", "preview-test")
	t.Setenv("DATABASE_URL", "")
	cfg, err := config.Load("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, err := repository.Open("sqlite:///images.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	images := service.NewImageService(r, cfg)
	app := gin.New()
	auth := service.NewAuthService(r, cfg.APIKey)
	NewImageHandler(images).RegisterAssets(app, app.Group("/api"), auth)
	// A reproducible opaque, non-square input. Both previews must keep the
	// entire frame, and the original must still be byte-for-byte available.
	src := image.NewNRGBA(image.Rect(0, 0, 1536, 1024))
	random := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < len(src.Pix); i += 4 {
		v := byte(random.Uint32())
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = v, byte(i>>11), byte(i>>8), 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	item, err := images.SaveOwned(t.Context(), buf.Bytes(), "http://localhost", service.Identity{ID: "admin", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/assets/" + item.AssetID
	fetch := func(url, key, etag string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", url, nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		out := httptest.NewRecorder()
		app.ServeHTTP(out, req)
		if out.Code != code {
			t.Fatalf("unexpected status: %d, want %d", out.Code, code)
		}
		return out
	}
	for variant, width := range map[string]int{"card": 720, "mini": 112} {
		link := path + "?preview=" + variant
		out := fetch(link, cfg.APIKey, "", 200)
		n := out.Body.Len()
		im, _, err := image.Decode(out.Body)
		if err != nil || im.Bounds().Dx() != width || im.Bounds().Dy() < width*2/3-1 || im.Bounds().Dy() > width*2/3+1 {
			t.Fatal("cropped preview", err)
		}
		tag := out.Header().Get("ETag")
		if tag == "" || out.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatal("missing revalidation")
		}
		fetch(link, cfg.APIKey, tag, http.StatusNotModified)
		fetch(link, "", tag, http.StatusUnauthorized)
		if n >= buf.Len()/5 {
			t.Fatal("oversized preview")
		}
		t.Logf("%s: %d bytes; original: %d bytes", variant, n, buf.Len())
	}
	if !bytes.Equal(fetch(path, cfg.APIKey, "", 200).Body.Bytes(), buf.Bytes()) {
		t.Fatal("changed original")
	}
	signed, _ := url.Parse(item.URL)
	if v := fetch(signed.RequestURI()+"&preview=card", "", "", 200).Header().Get("Cache-Control"); v != "private, no-store" {
		t.Fatal("shared link cached")
	}
	src.Pix[3] = 0
	buf.Reset()
	png.Encode(&buf, src.SubImage(image.Rect(0, 0, 20, 10)))
	alpha, err := encodePreview(buf.Bytes(), "card")
	if err != nil || http.DetectContentType(alpha) != "image/png" {
		t.Fatal("lost alpha channel")
	}
}
