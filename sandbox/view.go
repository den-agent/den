package sandbox

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // view reads GIF, its first frame
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // view reads WebP
)

// The limits of the images view shows. An image is downscaled to at most
// maxEdge on its long side and maxPixels in all, the size past which the
// models' own APIs downscale it anyway, so a larger one costs tokens for
// nothing.
const (
	maxViewFile   = 32 << 20   // bytes of a file view reads
	maxDecode     = 50_000_000 // pixels of an image view decodes
	maxEdge       = 1568
	maxPixels     = 1_150_000
	maxShown      = 1 << 20 // bytes of a file sent as it is; a larger PNG, once downscaled, is sent as a JPEG
	jpegQuality   = 85
	mediaTypePNG  = "image/png"
	mediaTypeJPEG = "image/jpeg"
)

// viewed is an image as view shows it, and the size of the file's.
type viewed struct {
	MediaType string `json:"media_type"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	FromW     int    `json:"from_width"`
	FromH     int    `json:"from_height"`
	Data      []byte `json:"data"`
}

// errNotImage is view's error for a file it cannot read as an image.
var errNotImage = errors.New(msgNotImage)

// view reads the image at path and downscales it. It runs in the sandbox,
// so a file made to exhaust a decoder exhausts the sandbox's limits, not
// the runtime's.
func view(path string) (string, *viewed, error) {
	path = resolve(path)
	st, err := os.Stat(path)
	switch {
	case err != nil:
		return path, nil, err
	case st.IsDir():
		return path, nil, fmt.Errorf("%s is a directory", path)
	case st.Size() > maxViewFile:
		return path, nil, fmt.Errorf(msgViewTooLarge, path, st.Size()>>20, maxViewFile>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return path, nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return path, nil, fmt.Errorf("%s: %w", filepath.Base(path), errNotImage)
	}
	if cfg.Width*cfg.Height > maxDecode {
		return path, nil, fmt.Errorf(msgViewTooManyPixels, path, cfg.Width, cfg.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return path, nil, fmt.Errorf("%s: %w", filepath.Base(path), errNotImage)
	}
	// Downscaled first, then turned upright: the limits do not depend on
	// which side is the long one, and there are fewer pixels to turn.
	small := downscale(src)
	o := exifOrientation(data)
	img := orient(small, o)
	b := img.Bounds()
	v := &viewed{Width: b.Dx(), Height: b.Dy(), FromW: cfg.Width, FromH: cfg.Height}
	if o >= 5 {
		v.FromW, v.FromH = cfg.Height, cfg.Width
	}
	// A PNG or JPEG that fits, is upright and is not too large is shown as
	// the file has it: nothing is lost, and the bytes are the file's on any
	// runtime. A file can be far larger than its pixels need, with data
	// after the image or in its metadata, and an image too large for the
	// provider would fail every later call of the conversation.
	if small == src && o == 1 && len(data) <= maxShown && (format == "jpeg" || format == "png") {
		v.MediaType, v.Data = "image/"+format, data
		return path, v, nil
	}
	// Otherwise GIF, WebP and PNG are sent as PNG, the form every model
	// takes, if that is not too large.
	if format != "jpeg" {
		var buf bytes.Buffer
		if err = png.Encode(&buf, img); err != nil {
			return path, nil, err
		}
		if buf.Len() <= maxShown {
			v.MediaType, v.Data = mediaTypePNG, buf.Bytes()
			return path, v, nil
		}
	}
	// A JPEG has no transparency: what is transparent turns white.
	flat := image.NewRGBA(b)
	draw.Draw(flat, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, b, img, b.Min, draw.Over)
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, flat, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return path, nil, err
	}
	v.MediaType, v.Data = mediaTypeJPEG, buf.Bytes()
	return path, v, nil
}

// downscale fits img within maxEdge and maxPixels, keeping its shape. An
// image that fits is returned as it is.
func downscale(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := math.Min(1, float64(maxEdge)/float64(max(w, h)))
	scale = math.Min(scale, math.Sqrt(float64(maxPixels)/float64(w*h)))
	if scale >= 1 {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}
