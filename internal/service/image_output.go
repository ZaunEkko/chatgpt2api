package service

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	chatgpt "github.com/ZaunEkko/chatgpt2api/internal/upstream"
	_ "golang.org/x/image/webp"
)

// ParseImageOutput validates the optional Images API output fields.
// Empty values keep the defaults: PNG and the upstream's own background.
func ParseImageOutput(format string, background string, compression *int) (chatgpt.ImageOutput, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "jpg" {
		format = "jpeg"
	}
	switch format {
	case "", "png", "jpeg", "webp", "gif":
	default:
		return chatgpt.ImageOutput{}, errors.New("output_format 只支持 png、jpeg、webp 或 gif")
	}
	background = strings.ToLower(strings.TrimSpace(background))
	switch background {
	case "", "auto", "transparent", "opaque":
	default:
		return chatgpt.ImageOutput{}, errors.New("background 只支持 auto、transparent 或 opaque")
	}
	if background == "transparent" && format == "jpeg" {
		return chatgpt.ImageOutput{}, errors.New("透明背景需要 png 或 webp 格式")
	}
	if compression != nil && (*compression < 0 || *compression > 100) {
		return chatgpt.ImageOutput{}, errors.New("output_compression 须为 0–100 的整数")
	}
	// Like the official API, compression only applies to lossy formats;
	// drop it elsewhere instead of failing clients that always send it.
	if format != "jpeg" && format != "webp" {
		compression = nil
	}
	return chatgpt.ImageOutput{Format: format, Compression: compression, Background: background}, nil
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
