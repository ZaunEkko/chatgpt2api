package service

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	"github.com/HugoSmits86/nativewebp"
	chatgpt "github.com/ZaunEkko/chatgpt2api/internal/upstream"
	_ "golang.org/x/image/webp"
)

// ParseImageOutput validates the optional Images API output fields.
// Empty values keep the defaults: PNG and the upstream's own background.
func ParseImageOutput(format string, background string, compression *int) (chatgpt.ImageOptions, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "jpg" {
		format = "jpeg"
	}
	switch format {
	case "", "png", "jpeg", "webp", "gif":
	default:
		return chatgpt.ImageOptions{}, errors.New("output_format 只支持 png、jpeg、webp 或 gif")
	}
	background = strings.ToLower(strings.TrimSpace(background))
	switch background {
	case "", "auto", "transparent", "opaque":
	default:
		return chatgpt.ImageOptions{}, errors.New("background 只支持 auto、transparent 或 opaque")
	}
	if background == "transparent" && format == "jpeg" {
		return chatgpt.ImageOptions{}, errors.New("透明背景需要 png 或 webp 格式")
	}
	if compression != nil && (*compression < 0 || *compression > 100) {
		return chatgpt.ImageOptions{}, errors.New("output_compression 须为 0–100 的整数")
	}
	// Like the official API, compression only applies to lossy formats;
	// drop it elsewhere instead of failing clients that always send it.
	if format != "jpeg" && format != "webp" {
		compression = nil
	}
	return chatgpt.ImageOptions{Format: format, Compression: compression, Background: background}, nil
}

// ImageFormat names the encoding of image bytes as the Images API does:
// png, jpeg, webp or gif. It returns "" for anything else.
func ImageFormat(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpeg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	}
	return ""
}

// imageFileType maps a detected format to the stored extension and MIME type.
// Unknown bytes keep the historical PNG naming.
func imageFileType(format string) (string, string) {
	switch format {
	case "jpeg":
		return ".jpg", "image/jpeg"
	case "webp":
		return ".webp", "image/webp"
	case "gif":
		return ".gif", "image/gif"
	}
	return ".png", "image/png"
}

func imagePixels(data []byte) (int, int) {
	value, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return value.Width, value.Height
}

// ParseImageExtras validates input_fidelity and partial_images. Previews only
// exist on a stream, so partial_images is dropped when stream is off.
func ParseImageExtras(fidelity string, partial int, stream bool) (string, int, error) {
	fidelity = strings.ToLower(strings.TrimSpace(fidelity))
	if fidelity != "" && fidelity != "low" && fidelity != "high" {
		return "", 0, errors.New("input_fidelity 只支持 low 或 high")
	}
	if partial < 0 || partial > 3 {
		return "", 0, errors.New("partial_images 须为 0–3 的整数")
	}
	if !stream {
		partial = 0
	}
	return fidelity, partial, nil
}

// defaultJPEGQuality applies when a client asks for JPEG without
// output_compression and the image has to be re-encoded locally.
const defaultJPEGQuality = 95

// conformImageFormat re-encodes a still image when the upstream ignored a
// requested jpeg or webp output. It never fakes an animation or a cut-out
// background, and returns ok=false whenever it leaves the bytes alone.
func conformImageFormat(data []byte, options chatgpt.ImageOptions) ([]byte, bool) {
	want := options.Format
	if want != "jpeg" && want != "webp" {
		return data, false
	}
	have := ImageFormat(data)
	// GIF may be animated; flattening it to one frame would lose content.
	if have == want || have == "" || have == "gif" {
		return data, false
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, false
	}
	var buffer bytes.Buffer
	switch want {
	case "jpeg":
		// JPEG has no alpha: compose onto white instead of letting
		// transparent pixels turn black.
		flat := image.NewRGBA(source.Bounds())
		draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), source, source.Bounds().Min, draw.Over)
		quality := defaultJPEGQuality
		if options.Compression != nil {
			quality = max(1, *options.Compression)
		}
		err = jpeg.Encode(&buffer, flat, &jpeg.Options{Quality: quality})
	case "webp":
		// The pure-Go encoder writes lossless WebP, which keeps transparency;
		// output_compression does not apply to it.
		err = nativewebp.Encode(&buffer, source, nil)
	}
	if err != nil || buffer.Len() == 0 {
		return data, false
	}
	return buffer.Bytes(), true
}
