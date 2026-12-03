package sandbox

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
)

// exifOrientation is the EXIF orientation of a JPEG or WebP file, 1 to 8,
// or 1 when it has none. A phone saves a photo as the sensor read it and
// says in this tag how to turn it; Go's decoders do not read the tag.
func exifOrientation(data []byte) int {
	switch {
	case len(data) > 2 && data[0] == 0xff && data[1] == 0xd8:
		return tiffOrientation(jpegExif(data))
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return tiffOrientation(webpExif(data))
	default:
		return 1
	}
}

var exifHeader = []byte("Exif\x00\x00")

// jpegExif is the TIFF data of a JPEG's EXIF segment, or nil.
func jpegExif(data []byte) []byte {
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xff {
			return nil
		}
		marker := data[i+1]
		switch {
		case marker == 0xff: // fill byte
			i++
			continue
		case marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7): // no length
			i += 2
			continue
		case marker == 0xda || marker == 0xd9: // the image data, or its end
			return nil
		default: // a segment with a length
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return nil
		}
		seg := data[i+4 : i+2+n]
		if marker == 0xe1 && bytes.HasPrefix(seg, exifHeader) {
			return seg[len(exifHeader):]
		}
		i += 2 + n
	}
	return nil
}

// webpExif is the TIFF data of a WebP's EXIF chunk, or nil.
func webpExif(data []byte) []byte {
	for i := 12; i+8 <= len(data); {
		n := int(binary.LittleEndian.Uint32(data[i+4:]))
		if n < 0 || n > len(data)-i-8 {
			return nil
		}
		if string(data[i:i+4]) == "EXIF" {
			// Some writers keep the JPEG segment's header.
			return bytes.TrimPrefix(data[i+8:i+8+n], exifHeader)
		}
		i += 8 + n + n%2
	}
	return nil
}

// tiffOrientation reads the orientation tag of the first IFD of TIFF data.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	ifd := int(order.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	n := int(order.Uint16(t[ifd:]))
	for e := ifd + 2; n > 0 && e+12 <= len(t); n, e = n-1, e+12 {
		const tagOrientation, typeShort = 0x0112, 3
		if order.Uint16(t[e:]) == tagOrientation && order.Uint16(t[e+2:]) == typeShort {
			if o := int(order.Uint16(t[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// orient turns img upright by EXIF orientation o. Orientations 5 to 8
// swap its width and height. An image with nothing to turn is returned as
// it is.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	src, ok := img.(*image.RGBA)
	if !ok {
		b := img.Bounds()
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := range dh {
		for dx := range dw {
			var sx, sy int
			switch o {
			case 2: // mirrored
				sx, sy = w-1-dx, dy
			case 3: // turned 180°
				sx, sy = w-1-dx, h-1-dy
			case 4: // flipped
				sx, sy = dx, h-1-dy
			case 5: // mirrored and turned
				sx, sy = dy, dx
			case 6: // to turn 90° clockwise
				sx, sy = dy, h-1-dx
			case 7:
				sx, sy = w-1-dy, h-1-dx
			default: // 8, to turn 90° counterclockwise
				sx, sy = w-1-dy, dx
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):][:4], src.Pix[src.PixOffset(sb.Min.X+sx, sb.Min.Y+sy):][:4])
		}
	}
	return dst
}
