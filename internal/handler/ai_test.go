package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

func allowParsedModel(_ context.Context, _ service.Identity, model string, _ bool) (string, error) {
	return model, nil
}

func TestParseImageRequestJSON(t *testing.T) {
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("png"))
	jpeg := base64.StdEncoding.EncodeToString([]byte("jpeg"))
	body := map[string]any{"prompt": "merge", "images": []any{png, map[string]any{"b64_json": jpeg}, map[string]any{"image_url": map[string]any{"url": png}}}}
	request, err := parseJSONImageRequest(t, "/v1/images/edits", body)
	if err != nil {
		t.Fatal(err)
	}
	if request.Model != "" {
		t.Fatalf("got model %q", request.Model)
	}
	if len(request.Images) != 3 || string(request.Images[0]) != "png" || string(request.Images[1]) != "jpeg" || string(request.Images[2]) != "png" {
		t.Fatalf("got images %#v", request.Images)
	}
}

func TestParseImageRequestKeepsModel(t *testing.T) {
	request, err := parseJSONImageRequest(t, "/v1/images/edits", map[string]any{"model": "gpt-image-2.6", "prompt": "edit", "image": base64.StdEncoding.EncodeToString([]byte("image"))})
	if err != nil {
		t.Fatal(err)
	}
	if request.Model != "gpt-image-2.6" {
		t.Fatalf("got model %q", request.Model)
	}
}

func TestParseImageRequestMultipart(t *testing.T) {
	body := bytes.NewBuffer(nil)
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("prompt", "merge"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct{ field, name, data string }{{"image", "one.png", "one"}, {"image", "two.jpg", "two"}, {"image[]", "three.webp", "three"}} {
		part, err := writer.CreateFormFile(file.field, file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(file.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	context := testContext(httptest.NewRequest(http.MethodPost, "/v1/images/edits", body))
	context.Request.Header.Set("Content-Type", writer.FormDataContentType())
	request, err := parseImageRequest(context, allowParsedModel)
	if err != nil {
		t.Fatal(err)
	}
	if len(request.Images) != 3 || string(request.Images[0]) != "one" || string(request.Images[1]) != "two" || string(request.Images[2]) != "three" {
		t.Fatalf("got images %#v", request.Images)
	}
}

func TestParseImageRequestValidation(t *testing.T) {
	if req, err := parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"prompt": "draw", "n": 10}); err != nil || req.Count != 10 {
		t.Fatalf("expected to accept 10 images, got %d (%v)", req.Count, err)
	}
	image := base64.StdEncoding.EncodeToString([]byte("image"))
	for _, test := range []struct {
		name, path string
		body       map[string]any
	}{
		{"prompt", "/v1/images/generations", map[string]any{}},
		{"count", "/v1/images/generations", map[string]any{"prompt": "draw", "n": 11}},
		{"fraction", "/v1/images/generations", map[string]any{"prompt": "draw", "n": 1.5}},
		{"no implicit batch", "/v1/images/generations", map[string]any{"prompts": []string{"a", "b"}}},
		{"no padding", "/v1/images/generations", map[string]any{"n": 3, "prompts": []string{"a", "b"}}},
		{"no blank items", "/v1/images/generations", map[string]any{"n": 2, "prompts": []string{"a", " "}}},
		{"edit image", "/v1/images/edits", map[string]any{"prompt": "edit"}},
		{"invalid image", "/v1/images/edits", map[string]any{"prompt": "edit", "image": image + "!"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseJSONImageRequest(t, test.path, test.body); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestPerImageDescriptions(t *testing.T) {
	req, err := parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"n": 2, "prompts": []string{"cat", "dog"}})
	if err != nil || req.PromptFor(0) != "cat" || req.PromptFor(1) != "dog" {
		t.Fatal(err, req.Prompts)
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	writer.WriteField("prompt", "ink")
	writer.WriteField("n", "2")
	writer.WriteField("prompts", "cat")
	writer.WriteField("prompts", "dog")
	part, err := writer.CreateFormFile("image", "ref.png")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("reference"))
	writer.Close()
	c := testContext(httptest.NewRequest(http.MethodPost, "/v1/images/edits", &buf))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	req, err = parseImageRequest(c, allowParsedModel)
	if err != nil || req.PromptFor(0) != "ink\ncat" || req.PromptFor(1) != "ink\ndog" || len(req.Images) != 1 {
		t.Fatal("edits must share style and reference, not subjects", err)
	}
}

func parseJSONImageRequest(t *testing.T, path string, body map[string]any) (request service.ImageRequest, err error) {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		return request, err
	}
	context := testContext(httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data)))
	context.Request.Header.Set("Content-Type", "application/json")
	return parseImageRequest(context, allowParsedModel)
}

func testContext(request *http.Request) *gin.Context {
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = request
	context.Set("identity", service.Identity{ID: "test", Role: "admin"})
	return context
}

func TestImageOutputOptions(t *testing.T) {
	req, err := parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"prompt": "icon", "output_format": "webp", "background": "transparent", "output_compression": 80})
	if err != nil || req.Options.Format != "webp" || req.Options.Background != "transparent" || req.Options.Compression == nil || *req.Options.Compression != 80 {
		t.Fatal("JSON output options not parsed", err, req.Options)
	}
	if req, err := parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"prompt": "plain"}); err != nil || req.Options.Format != "" || req.Options.Background != "" {
		t.Fatal("omitted options must keep defaults", err, req.Options)
	}
	for _, body := range []map[string]any{
		{"prompt": "x", "output_format": "svg"},
		{"prompt": "x", "output_format": "jpeg", "background": "transparent"},
		{"prompt": "x", "output_format": "jpeg", "output_compression": 1.5},
	} {
		if _, err := parseJSONImageRequest(t, "/v1/images/generations", body); err == nil {
			t.Fatal("accepted invalid output options", body)
		}
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	writer.WriteField("prompt", "edit")
	writer.WriteField("output_format", "gif")
	writer.WriteField("background", "opaque")
	part, err := writer.CreateFormFile("image", "ref.png")
	if err != nil {
		t.Fatal(err)
	}
	part.Write([]byte("reference"))
	writer.Close()
	c := testContext(httptest.NewRequest(http.MethodPost, "/v1/images/edits", &buf))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	if req, err := parseImageRequest(c, allowParsedModel); err != nil || req.Options.Format != "gif" || req.Options.Background != "opaque" {
		t.Fatal("multipart output options not parsed", err, req.Options)
	}
	req, err = parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"prompt": "x", "input_fidelity": "high", "partial_images": 2, "stream": true})
	if err != nil || req.Options.InputFidelity != "high" || req.Options.PartialImages != 2 {
		t.Fatal("input_fidelity or partial_images not parsed", err, req.Options)
	}
	if req, err := parseJSONImageRequest(t, "/v1/images/generations", map[string]any{"prompt": "x", "partial_images": 2}); err != nil || req.Options.PartialImages != 0 {
		t.Fatal("previews need stream", err, req.Options)
	}
	for _, body := range []map[string]any{
		{"prompt": "x", "input_fidelity": "max"},
		{"prompt": "x", "partial_images": 4, "stream": true},
		{"prompt": "x", "partial_images": 1.5, "stream": true},
	} {
		if _, err := parseJSONImageRequest(t, "/v1/images/generations", body); err == nil {
			t.Fatal("accepted invalid edit options", body)
		}
	}
}
