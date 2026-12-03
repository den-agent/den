package sandbox

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeImage(t *testing.T, name string, w, h int, encode func(*bytes.Buffer, image.Image) error) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x * 7), uint8(y * 13), uint8(x ^ y), uint8(255 - x%2)})
		}
	}
	var buf bytes.Buffer
	if err := encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func pngEnc(b *bytes.Buffer, img image.Image) error { return png.Encode(b, img) }
func jpegEnc(b *bytes.Buffer, img image.Image) error {
	return jpeg.Encode(b, img, &jpeg.Options{Quality: 90})
}

func TestView(t *testing.T) {
	for _, c := range []struct {
		name          string
		w, h          int
		enc           func(*bytes.Buffer, image.Image) error
		wantW, wantH  int
		wantMediaType string
	}{
		{"small.png", 300, 200, pngEnc, 300, 200, mediaTypePNG},
		{"wide.png", 3136, 1000, pngEnc, 1568, 500, ""}, // a PNG of noise is large: it may go as a JPEG
		{"photo.jpg", 2000, 2000, jpegEnc, 1072, 1072, mediaTypeJPEG},
	} {
		path, v, err := view(writeImage(t, c.name, c.w, c.h, c.enc))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if v.Width != c.wantW || v.Height != c.wantH || v.FromW != c.w || v.FromH != c.h || (c.wantMediaType != "" && v.MediaType != c.wantMediaType) {
			t.Errorf("%s: %dx%d from %dx%d as %s", c.name, v.Width, v.Height, v.FromW, v.FromH, v.MediaType)
		}
		if v.Width*v.Height > maxPixels || max(v.Width, v.Height) > maxEdge {
			t.Errorf("%s: shown at %dx%d, over the limits", c.name, v.Width, v.Height)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(v.Data))
		if err != nil || cfg.Width != v.Width || "image/"+format != v.MediaType {
			t.Errorf("%s: the data is %v %s %dx%d", c.name, err, format, cfg.Width, cfg.Height)
		}
		if !strings.HasSuffix(path, c.name) {
			t.Errorf("%s: path %s", c.name, path)
		}
		if file, _ := os.ReadFile(path); (v.Width == c.w) != bytes.Equal(file, v.Data) {
			t.Errorf("%s: the file's bytes are shown %v, want only when it fits", c.name, bytes.Equal(file, v.Data))
		}
	}

	text := filepath.Join(t.TempDir(), "notes.pdf")
	os.WriteFile(text, []byte("%PDF-1.7 not an image"), 0o644)
	if _, _, err := view(text); !errors.Is(err, errNotImage) {
		t.Errorf("a PDF: %v", err)
	}
	if _, _, err := view(t.TempDir()); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("a directory: %v", err)
	}
	// A header that claims more pixels than view decodes.
	huge := filepath.Join(t.TempDir(), "huge.png")
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)))
	data := buf.Bytes()
	// IHDR's width and height are bytes 16 to 24, and its CRC 29 to 33.
	copy(data[16:24], []byte{0, 0, 0x27, 0x10, 0, 0, 0x27, 0x10}) // 10000x10000
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	os.WriteFile(huge, data, 0o644)
	if _, _, err := view(huge); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("100 megapixels: %v", err)
	}
}
