package upstream

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestNativeImageFamilyAndExplicitConflicts(t *testing.T) {
	const wanted = "gpt-image-2.6-sunburst"
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	read := func(top, item string) (*CodexImage, error) {
		body := fmt.Sprintf(`{"model":%q,"size":"3x2","data":[{"model":%q,"b64_json":%q}]}`, top, item, base64.StdEncoding.EncodeToString(data.Bytes()))
		return readNativeImage(strings.NewReader(body), wanted)
	}
	for _, v := range [][3]string{
		{"gpt-image-2-codex", "", "gpt-image-2-codex"},
		{"gpt-image-2-codex", wanted, wanted},
		{wanted + "-2026-12-18", "", wanted + "-2026-12-18"},
		{"", "", ""},
	} {
		got, err := read(v[0], v[1])
		if err != nil || !bytes.Equal(got.Data, data.Bytes()) || got.Model != v[2] || got.Size != "3x2" {
			t.Fatalf("unexpected response for %q: %v", v, err)
		}
	}
	for _, v := range [][2]string{
		{"gpt-image-2-codex", "gpt-image-2.6-flare"},
		{"gpt-image-2.5-sunburst", wanted},
		{"gpt-image-2", ""},
		{"", "gpt-image-2-codex"},
	} {
		if _, err := read(v[0], v[1]); !errors.Is(err, ErrImageModelMismatch) {
			t.Fatalf("accepted conflicting model %q: %v", v, err)
		}
	}
}

func TestExplicitImageVariant(t *testing.T) {
	const model = "gpt-image-2.6-sunburst"
	for _, edit := range []bool{false, true} {
		path := "/images/generations"
		var refs []string
		if edit {
			path = "/images/edits"
			refs = []string{"iVBORw0KGgo="}
		}
		url, body, err := nativeImageRequest("https://example.test/responses", "square", model, refs, "1024x1024", "low", ImageOutput{})
		var data map[string]any
		if err != nil || url != "https://example.test"+path || json.Unmarshal(body, &data) != nil || data["model"] != model || (data["images"] != nil) != edit || data["tools"] != nil {
			t.Fatal(url, string(body), err)
		}
	}
	for _, bad := range []string{`{"data":[]}`, `{"data":[{"model":"gpt-image-2","b64_json":"aQ=="}]}`, `{"data":[{"b64_json":"?"}]}`} {
		if _, err := readNativeImage(strings.NewReader(bad), model); err == nil {
			t.Fatal("accepted invalid image", bad)
		}
	}
}

func TestImageOutputReachesUpstream(t *testing.T) {
	const model = "gpt-image-2.6-sunburst"
	read := func(output ImageOutput) map[string]any {
		_, body, err := nativeImageRequest("https://example.test/responses", "square", model, nil, "1024x1024", "high", output)
		var data map[string]any
		if err != nil || json.Unmarshal(body, &data) != nil {
			t.Fatal(string(body), err)
		}
		return data
	}
	if data := read(ImageOutput{}); data["output_format"] != "png" || data["background"] != nil || data["output_compression"] != nil {
		t.Fatal("zero output must keep the PNG default", data)
	}
	level := 60
	data := read(ImageOutput{Format: "webp", Compression: &level, Background: "transparent"})
	if data["output_format"] != "webp" || data["background"] != "transparent" || data["output_compression"] != float64(60) {
		t.Fatal("output fields not forwarded", data)
	}
	tool := map[string]any{}
	ImageOutput{Format: "gif", Compression: &level}.Apply(tool)
	if tool["output_format"] != "gif" || tool["output_compression"] != nil {
		t.Fatal("compression must only reach lossy formats", tool)
	}
}

func TestNativeImageAcceptsRequestedFormats(t *testing.T) {
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(data.Bytes()))
	if _, err := readNativeImage(strings.NewReader(body), "gpt-image-2.6-sunburst"); err != nil {
		t.Fatal("rejected a JPEG the request asked for", err)
	}
}
