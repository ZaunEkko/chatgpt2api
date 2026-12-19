package service

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	chatgpt "github.com/ZaunEkko/chatgpt2api/internal/upstream"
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

func TestConformImageFormat(t *testing.T) {
	// Half transparent, half opaque red: JPEG must flatten onto white.
	frame := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for x := 0; x < 4; x++ {
		for y := 0; y < 2; y++ {
			if x >= 2 {
				frame.Set(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
	}
	var source bytes.Buffer
	if err := png.Encode(&source, frame); err != nil {
		t.Fatal(err)
	}
	level := 70
	jpegData, ok := conformImageFormat(source.Bytes(), chatgpt.ImageOptions{Format: "jpeg", Compression: &level})
	if !ok || ImageFormat(jpegData) != "jpeg" {
		t.Fatal("png was not re-encoded as jpeg", ok)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(jpegData))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := decoded.At(0, 0).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("transparent pixels must become white, got %d,%d,%d", r>>8, g>>8, b>>8)
	}
	webpData, ok := conformImageFormat(source.Bytes(), chatgpt.ImageOptions{Format: "webp"})
	if !ok || ImageFormat(webpData) != "webp" {
		t.Fatal("png was not re-encoded as webp", ok)
	}
	if back, _, err := image.Decode(bytes.NewReader(webpData)); err != nil || back.Bounds().Dx() != 4 {
		t.Fatal("webp output must decode", err)
	} else if _, _, _, a := back.At(0, 0).RGBA(); a != 0 {
		t.Fatal("lossless webp must keep transparency")
	}
	var animated bytes.Buffer
	if err := gif.Encode(&animated, frame, nil); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		data    []byte
		options chatgpt.ImageOptions
	}{
		{source.Bytes(), chatgpt.ImageOptions{}},
		{source.Bytes(), chatgpt.ImageOptions{Format: "png"}},
		{source.Bytes(), chatgpt.ImageOptions{Format: "gif"}},
		{animated.Bytes(), chatgpt.ImageOptions{Format: "jpeg"}},
		{jpegData, chatgpt.ImageOptions{Format: "jpeg"}},
		{[]byte("not an image"), chatgpt.ImageOptions{Format: "webp"}},
	} {
		if out, ok := conformImageFormat(test.data, test.options); ok || !bytes.Equal(out, test.data) {
			t.Fatalf("must leave bytes alone for %+v", test.options)
		}
	}
}

func TestParseImageExtras(t *testing.T) {
	if fidelity, partial, err := ParseImageExtras("HIGH", 2, true); err != nil || fidelity != "high" || partial != 2 {
		t.Fatal(fidelity, partial, err)
	}
	if _, partial, err := ParseImageExtras("", 2, false); err != nil || partial != 0 {
		t.Fatal("previews need a stream", partial, err)
	}
	for _, bad := range []struct {
		fidelity string
		partial  int
	}{{"medium", 0}, {"", 4}, {"", -1}} {
		if _, _, err := ParseImageExtras(bad.fidelity, bad.partial, true); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
