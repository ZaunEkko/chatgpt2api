package upstream

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"slices"
	"strings"

	http "github.com/bogdanfinn/fhttp"
)

// Image variants are independent of the chat controller list. Only route
// exact supported IDs to Images, never an unqualified family or snapshot.
func NativeImageVariants() []string {
	return []string{"gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "gpt-image-2.6-flare", "gpt-image-2.6-sunburst"}
}

func IsNativeImageVariant(model string) bool { return slices.Contains(NativeImageVariants(), model) }

func nativeImageRequest(base, prompt, model string, images []string, size, quality string) (string, []byte, error) {
	path := "/images/generations"
	payload := map[string]any{"model": model, "prompt": prompt, "output_format": "png"}
	if size != "" {
		payload["size"] = size
	}
	if quality != "" {
		payload["quality"] = quality
	}
	if len(images) > 0 {
		path = "/images/edits"
		inputs := make([]map[string]string, 0, len(images))
		for _, encoded := range images {
			if !strings.HasPrefix(encoded, "data:image/") {
				data, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					return "", nil, err
				}
				mime := stdhttp.DetectContentType(data)
				if !strings.HasPrefix(mime, "image/") {
					return "", nil, errors.New("不支持的参考图格式")
				}
				encoded = "data:" + mime + ";base64," + encoded
			}
			inputs = append(inputs, map[string]string{"image_url": encoded})
		}
		payload["images"] = inputs
	}
	data, err := json.Marshal(payload)
	return strings.TrimSuffix(base, "/responses") + path, data, err
}

// Responses can choose its own tool model. An explicit variant must never
// silently retry through that bridge.
func (c *CodexAPI) nativeImage(ctx context.Context, prompt, model string, images []string, size, quality string) ([]byte, error) {
	endpoint, body, err := nativeImageRequest(c.baseurl, prompt, model, images, size, quality)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range c.Headers() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Del("OpenAI-Beta")
	client, err := c.proxy.TLSClient(c.accountProxy, false, 1200)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, responseError(req.URL.Path, res)
	}
	return readNativeImage(res.Body, model)
}

func readNativeImage(body io.Reader, wanted string) ([]byte, error) {
	var response struct {
		Model string `json:"model"`
		Data  []struct {
			Model string `json:"model"`
			Image []byte `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 64<<20)).Decode(&response); err != nil {
		return nil, err
	}
	if len(response.Data) == 0 || len(response.Data[0].Image) == 0 {
		return nil, errors.New("Codex 图片接口没有返回图片")
	}
	model := response.Data[0].Model
	if model == "" {
		model = response.Model
	}
	if model != "" && model != wanted && !strings.HasPrefix(model, wanted+"-") {
		return nil, errors.New("返回的生图模型与请求的版本不一致")
	}
	return response.Data[0].Image, nil
}
