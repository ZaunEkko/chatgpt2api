package service

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestParseImageOutput(t *testing.T) {
	seventy := 70
	tooHigh := 101
	ok := []struct {
		format, background string
		compression        *int
		want               string
		keepCompression    bool
	}{
		{"", "", nil, "", false},
		{"PNG", "auto", nil, "png", false},
		{"jpg", "opaque", &seventy, "jpeg", true},
		{"webp", "transparent", &seventy, "webp", true},
		{"gif", "", nil, "gif", false},
		// Compression only applies to lossy formats and is dropped elsewhere.
		{"png", "", &seventy, "png", false},
	}
	for _, test := range ok {
		output, err := ParseImageOutput(test.format, test.background, test.compression)
		if err != nil || output.Format != test.want || (output.Compression != nil) != test.keepCompression {
			t.Fatalf("%+v: got %+v, %v", test, output, err)
		}
	}
	bad := []struct {
		format, background string
		compression        *int
	}{
		{"svg", "", nil},
		{"png", "white", nil},
		{"jpeg", "transparent", nil},
		{"jpeg", "", &tooHigh},
	}
	for _, test := range bad {
		if _, err := ParseImageOutput(test.format, test.background, test.compression); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
}

func TestImageFormatAndFileType(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 4, 3))
	encode := map[string]func(*bytes.Buffer) error{
		"png":  func(b *bytes.Buffer) error { return png.Encode(b, frame) },
		"jpeg": func(b *bytes.Buffer) error { return jpeg.Encode(b, frame, nil) },
		"gif":  func(b *bytes.Buffer) error { return gif.Encode(b, frame, nil) },
	}
	ext := map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif"}
	for format, write := range encode {
		var data bytes.Buffer
		if err := write(&data); err != nil {
			t.Fatal(err)
		}
		if got := ImageFormat(data.Bytes()); got != format {
			t.Fatalf("%s detected as %q", format, got)
		}
		if width, height := imagePixels(data.Bytes()); width != 4 || height != 3 {
			t.Fatalf("%s pixels %dx%d", format, width, height)
		}
		if got, _ := imageFileType(format); got != ext[format] {
			t.Fatalf("%s stored as %s", format, got)
		}
	}
	// A minimal RIFF/WEBP header is enough for content sniffing.
	webp := append([]byte("RIFF\x1a\x00\x00\x00WEBPVP8 "), make([]byte, 14)...)
	if got := ImageFormat(webp); got != "webp" {
		t.Fatalf("webp detected as %q", got)
	}
	if ext, mime := imageFileType(""); ext != ".png" || mime != "image/png" {
		t.Fatal("unknown bytes must keep PNG naming", ext, mime)
	}
}
