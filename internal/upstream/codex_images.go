package upstream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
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

var ErrImageModelMismatch = errors.New("上游返回了其他图片模型，已停止重试，请检查所选模型。")

// ImageOptions carries the optional Images API fields. The zero value
// keeps the previous behavior: PNG, upstream default background, no mask,
// one non-streaming result.
type ImageOptions struct {
	Format      string // png, jpeg, webp or gif; empty means png
	Compression *int   // 0-100, sent only with jpeg or webp
	Background  string // auto, transparent or opaque; empty leaves it to upstream

	// Edit-only inputs.
	InputFidelity string // low or high; empty leaves it to upstream
	Mask          []byte // image whose transparent area marks what to change in the first input

	// PartialImages asks for 1-3 low-detail previews while the image renders.
	// OnPartial receives each preview; streaming needs both.
	PartialImages int
	OnPartial     func(index int, data []byte)
}

func (o ImageOptions) streaming() bool { return o.PartialImages > 0 && o.OnPartial != nil }

// Apply writes the options into an Images request or an image_generation
// tool definition. maskKey names the mask field of that target.
func (o ImageOptions) Apply(target map[string]any, edit bool, maskKey string) {
	format := o.Format
	if format == "" {
		format = "png"
	}
	target["output_format"] = format
	if o.Compression != nil && (format == "jpeg" || format == "webp") {
		target["output_compression"] = *o.Compression
	}
	if o.Background != "" {
		target["background"] = o.Background
	}
	if edit && o.InputFidelity != "" {
		target["input_fidelity"] = o.InputFidelity
	}
	if edit && len(o.Mask) > 0 {
		target[maskKey] = map[string]string{"image_url": imageDataURL(o.Mask)}
	}
	if o.streaming() {
		target["partial_images"] = o.PartialImages
	}
}

func imageDataURL(data []byte) string {
	return "data:" + stdhttp.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data)
}

type CodexImage struct {
	Data  []byte
	Model string
	Size  string
}

func nativeImageRequest(base, prompt, model string, images []string, size, quality string, output ImageOptions) (string, []byte, error) {
	path := "/images/generations"
	payload := map[string]any{"model": model, "prompt": prompt}
	output.Apply(payload, len(images) > 0, "mask")
	if output.streaming() {
		payload["stream"] = true
	}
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
func (c *CodexAPI) nativeImage(ctx context.Context, prompt, model string, images []string, size, quality string, output ImageOptions) (*CodexImage, error) {
	endpoint, body, err := nativeImageRequest(c.baseurl, prompt, model, images, size, quality, output)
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
	if output.streaming() {
		req.Header.Set("Accept", "text/event-stream")
	}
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
	// An upstream that ignores stream answers plain JSON; read either.
	if output.streaming() && strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		return readNativeStream(res.Body, model, output.OnPartial)
	}
	return readNativeImage(res.Body, model)
}

// readNativeStream reads an Images API event stream: *.partial_image
// previews go to onPartial, *.completed carries the final image.
func readNativeStream(body io.Reader, wanted string, onPartial func(int, []byte)) (*CodexImage, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 64<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var event struct {
			Type         string         `json:"type"`
			Image        []byte         `json:"b64_json"`
			PartialIndex int            `json:"partial_image_index"`
			Model        string         `json:"model"`
			Size         string         `json:"size"`
			Error        map[string]any `json:"error"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &event) != nil {
			continue
		}
		switch {
		case event.Error != nil:
			return nil, errors.New("Codex 图片生成失败: " + messageString(event.Error))
		case strings.HasSuffix(event.Type, ".partial_image") && len(event.Image) > 0:
			onPartial(event.PartialIndex, event.Image)
		case strings.HasSuffix(event.Type, ".completed") && len(event.Image) > 0:
			if event.Model != "" && event.Model != wanted && !strings.HasPrefix(event.Model, wanted+"-") && event.Model != "gpt-image-2-codex" {
				return nil, ErrImageModelMismatch
			}
			if _, _, err := image.DecodeConfig(bytes.NewReader(event.Image)); err != nil {
				return nil, errors.New("Codex 图片接口没有返回有效的图片")
			}
			return &CodexImage{Data: event.Image, Model: event.Model, Size: event.Size}, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("Codex 图片接口没有返回图片")
}

func readNativeImage(body io.Reader, wanted string) (*CodexImage, error) {
	var response struct {
		Model string `json:"model"`
		Size  string `json:"size"`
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
	item := response.Data[0]
	// The native endpoint can report only its Codex family at the top
	// level. Never let that override a conflicting per-image variant.
	family := response.Model == "gpt-image-2-codex" && IsNativeImageVariant(wanted)
	matches := func(model string) bool {
		return model == "" || model == wanted || strings.HasPrefix(model, wanted+"-")
	}
	if (!family && !matches(response.Model)) || !matches(item.Model) {
		return nil, ErrImageModelMismatch
	}
	// The requested output_format decides the encoding, so accept any
	// format the decoders registered in convert.go understand.
	if _, _, err := image.DecodeConfig(bytes.NewReader(item.Image)); err != nil {
		return nil, errors.New("Codex 图片接口没有返回有效的图片")
	}
	model := item.Model
	if model == "" {
		model = response.Model
	}
	return &CodexImage{Data: item.Image, Model: model, Size: response.Size}, nil
}
