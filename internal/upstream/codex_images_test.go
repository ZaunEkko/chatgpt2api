package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExplicitImageVariant(t *testing.T) {
	const model = "gpt-image-2.6-sunburst"
	for _, edit := range []bool{false, true} {
		path := "/images/generations"
		var refs []string
		if edit {
			path = "/images/edits"
			refs = []string{"iVBORw0KGgo="}
		}
		url, body, err := nativeImageRequest("https://example.test/responses", "square", model, refs, "1024x1024", "low")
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
