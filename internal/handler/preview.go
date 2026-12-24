package handler

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gin-gonic/gin"
)

// Only encoded previews are cached; asset authentication runs before every hit.
// Bound both the encoded data and the number of concurrent full-size decodes.
type previewCache struct {
	sync.Mutex
	items map[string][]byte
	bytes int
}

func (p *previewCache) get(key string) []byte {
	p.Lock()
	defer p.Unlock()
	return p.items[key]
}

func (p *previewCache) put(key string, data []byte) {
	p.Lock()
	defer p.Unlock()
	const capacity = 24 << 20
	if len(data) > capacity || p.items[key] != nil {
		return
	}
	if p.items == nil {
		p.items = make(map[string][]byte)
	}
	for k, v := range p.items {
		if p.bytes+len(data) <= capacity && len(p.items) < 512 {
			break
		}
		delete(p.items, k)
		p.bytes -= len(v)
	}
	p.items[key] = data
	p.bytes += len(data)
}

func encodePreview(data []byte, size string) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	edge, quality := 720, 82
	if size == "mini" {
		edge, quality = 112, 74
	}
	dst := imaging.Fit(src, edge, edge, imaging.Linear)
	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality})
	} else {
		err = png.Encode(&out, dst)
	}
	return out.Bytes(), err
}

func (h *ImageHandler) preview(c *gin.Context, rel, size string) {
	// File paths include a random ID. Account for locally compressed or
	// replaced originals as well, without writing derivatives into the gallery.
	key := size + ":" + rel
	if path, err := h.service.LocalPath(rel); err == nil {
		if info, err := os.Stat(path); err == nil {
			key += fmt.Sprintf(":%d:%d", info.ModTime().UnixNano(), info.Size())
		}
	}
	data := h.previews.get(key)
	if data == nil {
		select {
		case h.slots <- struct{}{}:
		case <-c.Request.Context().Done():
			return
		}
		var err error
		func() {
			defer func() { <-h.slots }()
			if data = h.previews.get(key); data != nil {
				return
			}
			var raw []byte
			raw, err = h.service.Bytes(c.Request.Context(), rel)
			if err == nil {
				data, err = encodePreview(raw, size)
			}
			if err == nil {
				h.previews.put(key, data)
			}
		}()
		if err != nil {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
	}
	c.Header("ETag", fmt.Sprintf("\"%x\"", sha256.Sum256(data)))
	c.Header("Content-Type", http.DetectContentType(data))
	http.ServeContent(c.Writer, c.Request, "", time.Time{}, bytes.NewReader(data))
}
