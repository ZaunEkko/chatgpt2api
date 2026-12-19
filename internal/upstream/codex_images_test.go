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
		url, body, err := nativeImageRequest("https://example.test/responses", "square", model, refs, "1024x1024", "low", ImageOptions{})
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
	read := func(output ImageOptions) map[string]any {
		_, body, err := nativeImageRequest("https://example.test/responses", "square", model, nil, "1024x1024", "high", output)
		var data map[string]any
		if err != nil || json.Unmarshal(body, &data) != nil {
			t.Fatal(string(body), err)
		}
		return data
	}
	if data := read(ImageOptions{}); data["output_format"] != "png" || data["background"] != nil || data["output_compression"] != nil {
		t.Fatal("zero output must keep the PNG default", data)
	}
	level := 60
	data := read(ImageOptions{Format: "webp", Compression: &level, Background: "transparent"})
	if data["output_format"] != "webp" || data["background"] != "transparent" || data["output_compression"] != float64(60) {
		t.Fatal("output fields not forwarded", data)
	}
	tool := map[string]any{}
	ImageOptions{Format: "gif", Compression: &level}.Apply(tool, false, "input_image_mask")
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

func TestEditOptionsReachUpstream(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	mask := source.Bytes()
	input := base64.StdEncoding.EncodeToString(mask)
	options := ImageOptions{InputFidelity: "high", Mask: mask, PartialImages: 2, OnPartial: func(int, []byte) {}}
	_, body, err := nativeImageRequest("https://example.test/responses", "edit", "gpt-image-2.6-flare", []string{input}, "1024x1024", "auto", options)
	var data map[string]any
	if err != nil || json.Unmarshal(body, &data) != nil {
		t.Fatal(string(body), err)
	}
	maskField, _ := data["mask"].(map[string]any)
	if data["input_fidelity"] != "high" || !strings.HasPrefix(fmt.Sprint(maskField["image_url"]), "data:image/png;base64,") || data["stream"] != true || data["partial_images"] != float64(2) {
		t.Fatal("edit options not forwarded", data)
	}
	tool := map[string]any{}
	options.Apply(tool, true, "input_image_mask")
	if tool["input_image_mask"] == nil || tool["mask"] != nil {
		t.Fatal("the tool takes its mask as input_image_mask", tool)
	}
	// Generations have no input image to mask or keep faithful to.
	plain := map[string]any{}
	ImageOptions{InputFidelity: "high", Mask: mask}.Apply(plain, false, "mask")
	if plain["input_fidelity"] != nil || plain["mask"] != nil || plain["partial_images"] != nil {
		t.Fatal("edit-only fields leaked into a generation", plain)
	}
}

func TestReadNativeStream(t *testing.T) {
	var still bytes.Buffer
	if err := jpeg.Encode(&still, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(still.Bytes())
	stream := fmt.Sprintf("event: image_generation.partial_image\ndata: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":0,\"b64_json\":%q}\n\n"+
		"event: image_generation.partial_image\ndata: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":1,\"b64_json\":%q}\n\n"+
		"event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":%q,\"size\":\"2x2\"}\n\n", encoded, encoded, encoded)
	var previews []int
	result, err := readNativeStream(strings.NewReader(stream), "gpt-image-2.6-flare", func(index int, data []byte) { previews = append(previews, index) })
	if err != nil || result.Size != "2x2" || !bytes.Equal(result.Data, still.Bytes()) {
		t.Fatal(result, err)
	}
	if fmt.Sprint(previews) != "[0 1]" {
		t.Fatal("previews not delivered in order", previews)
	}
	if _, err := readNativeStream(strings.NewReader("data: {\"type\":\"error\",\"error\":{\"message\":\"boom\"}}\n\n"), "gpt-image-2.6-flare", func(int, []byte) {}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatal("stream error not surfaced", err)
	}
}

func TestResponsesStreamDeliversPartialImages(t *testing.T) {
	preview := base64.StdEncoding.EncodeToString([]byte("preview"))
	final := base64.StdEncoding.EncodeToString([]byte("final"))
	stream := fmt.Sprintf("data: {\"type\":\"response.image_generation_call.partial_image\",\"partial_image_index\":0,\"partial_image_b64\":%q}\n\n"+
		"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"image_generation_call\",\"result\":%q}}\n\n", preview, final)
	var got []string
	data, err := (&CodexAPI{}).readImage(strings.NewReader(stream), func(index int, data []byte) { got = append(got, fmt.Sprint(index, string(data))) })
	if err != nil || string(data) != "final" || fmt.Sprint(got) != "[0preview]" {
		t.Fatal(string(data), got, err)
	}
}
