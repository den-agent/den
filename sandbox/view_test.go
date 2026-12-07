package sandbox

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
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

// F-BOX-06 2, 3, 4, 5, A2, E2, E3.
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

// withOrientation is a JPEG with an EXIF segment that holds orientation o,
// big-endian if mm, put right after the start of image.
func withOrientation(file []byte, o uint16, mm bool) []byte {
	var order binary.AppendByteOrder = binary.LittleEndian
	tiff := []byte("II*\x00\x08\x00\x00\x00")
	if mm {
		order, tiff = binary.BigEndian, []byte("MM\x00*\x00\x00\x00\x08")
	}
	tiff = order.AppendUint16(tiff, 1)      // one entry
	tiff = order.AppendUint16(tiff, 0x0112) // orientation
	tiff = order.AppendUint16(tiff, 3)      // SHORT
	tiff = order.AppendUint32(tiff, 1)
	tiff = order.AppendUint16(tiff, o)
	tiff = append(tiff, 0, 0, 0, 0, 0, 0) // padding, then no next IFD
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1}, byte((len(seg)+2)>>8), byte(len(seg)+2))
	out = append(out, seg...)
	return append(out, file[2:]...)
}

// F-BOX-06 4.
func TestViewOrientation(t *testing.T) {
	// 40x20: red on the left half, blue on the right.
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 20 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	red := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > 0xc000 && b < 0x4000 }
	blue := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return b > 0xc000 && r < 0x4000 }
	for _, c := range []struct {
		o                         uint16
		w, h                      int
		topLeftRed, bottomEndBlue bool // the pixel at (2,2) and the one at the far corner
	}{
		{1, 40, 20, true, true},
		{3, 40, 20, false, false}, // turned 180°: blue on the left
		{6, 20, 40, true, true},   // turned clockwise: red on top
		{8, 20, 40, false, false}, // turned counterclockwise: blue on top
	} {
		for _, mm := range []bool{false, true} {
			path := filepath.Join(t.TempDir(), "photo.jpg")
			os.WriteFile(path, withOrientation(buf.Bytes(), c.o, mm), 0o644)
			_, v, err := view(path)
			if err != nil {
				t.Fatal(err)
			}
			if v.Width != c.w || v.Height != c.h || v.FromW != c.w || v.FromH != c.h {
				t.Errorf("orientation %d: %dx%d from %dx%d, want %dx%d", c.o, v.Width, v.Height, v.FromW, v.FromH, c.w, c.h)
				continue
			}
			got, _, err := image.Decode(bytes.NewReader(v.Data))
			if err != nil {
				t.Fatal(err)
			}
			if red(got.At(2, 2)) != c.topLeftRed || blue(got.At(c.w-3, c.h-3)) != c.bottomEndBlue {
				t.Errorf("orientation %d (MM %v): top left %v, far corner %v", c.o, mm, got.At(2, 2), got.At(c.w-3, c.h-3))
			}
			if file, _ := os.ReadFile(path); (c.o == 1) != bytes.Equal(file, v.Data) {
				t.Errorf("orientation %d: the file's bytes are shown %v, want only when upright", c.o, bytes.Equal(file, v.Data))
			}
		}
	}
}

// F-BOX-06 4.
func TestOrientEveryWay(t *testing.T) {
	// 3x2, each pixel its own value: where each lands, per orientation.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		src.Set(i%3, i/3, color.RGBA{uint8(i), 0, 0, 255})
	}
	want := map[int][]uint8{ // the dst's pixels in row order
		2: {2, 1, 0, 5, 4, 3},
		3: {5, 4, 3, 2, 1, 0},
		4: {3, 4, 5, 0, 1, 2},
		5: {0, 3, 1, 4, 2, 5},
		6: {3, 0, 4, 1, 5, 2},
		7: {5, 2, 4, 1, 3, 0},
		8: {2, 5, 1, 4, 0, 3},
	}
	for o, w := range want {
		dst, ok := orient(src, o).(*image.RGBA)
		if !ok {
			t.Fatalf("orientation %d: not an RGBA", o)
		}
		var got []uint8
		for i := 0; i < len(dst.Pix); i += 4 {
			got = append(got, dst.Pix[i])
		}
		if !bytes.Equal(got, w) {
			t.Errorf("orientation %d: %v, want %v", o, got, w)
		}
	}
	if orient(src, 1) != image.Image(src) {
		t.Error("orientation 1 copied the image")
	}
}

// F-BOX-06 A2.
func TestViewLargeFileSmallImage(t *testing.T) {
	// A JPEG that fits but is mostly data after its end, as a motion photo
	// or a file with a payload appended has.
	path := writeImage(t, "padded.jpg", 300, 200, jpegEnc)
	file, _ := os.ReadFile(path)
	os.WriteFile(path, append(file, make([]byte, 2<<20)...), 0o644)
	_, v, err := view(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Data) > maxShown || v.MediaType != mediaTypeJPEG || v.Width != 300 {
		t.Errorf("%d bytes as %s at %d wide, want a JPEG of at most %d", len(v.Data), v.MediaType, v.Width, maxShown)
	}
}

// F-BOX-06 4.
func TestExifOrientationMalformed(t *testing.T) {
	for _, data := range [][]byte{
		nil,
		{0xff, 0xd8},
		{0xff, 0xd8, 0xff, 0xe1, 0xff, 0xff, 'E'},                // a length past the end
		{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x0a, 'E', 'x', 'i', 'f'}, // cut
		[]byte("RIFF\x00\x00\x00\x00WEBPEXIF\xff\xff\xff\xff"),
		withOrientation([]byte{0xff, 0xd8}, 9, false),
	} {
		if o := exifOrientation(data); o != 1 {
			t.Errorf("%q: %d, want 1", data, o)
		}
	}
}

// A GIF is shown as a PNG.
// F-BOX-06 A1.
func TestViewGIF(t *testing.T) {
	path := writeImage(t, "anim.gif", 30, 20, func(b *bytes.Buffer, img image.Image) error { return gif.Encode(b, img, nil) })
	_, v, err := view(path)
	if err != nil || v.MediaType != mediaTypePNG || v.Width != 30 {
		t.Fatalf("%+v %v", v, err)
	}
}

// An image view shows outside a tool call that can hold it fails.
// F-BOX-06 1, 6, E5.
func TestViewOutsideACall(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	data, _ := os.ReadFile(writeImage(t, "a.png", 4, 4, pngEnc))
	os.WriteFile(filepath.Join(ws, "a.png"), data, 0o644)
	if _, err := call(t, tools["view"], map[string]any{"path": "a.png"}); err == nil || !strings.Contains(err.Error(), "AddImage") {
		t.Fatalf("got %v", err)
	}
}
