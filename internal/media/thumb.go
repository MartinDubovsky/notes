package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbSide  = 800
	maxDecoded = 256 << 20 // bytes of memory one decoded picture may take
)

var errPicture = errors.New("picture cannot be decoded safely")

// decoding is limited to one picture at a time, which keeps memory use flat.
var decoding = make(chan struct{}, 1)

type picture struct {
	width, height int // as displayed
	thumb         []byte
}

// dimensions reads only the header. perPixel is the memory that decoding takes for each pixel.
func dimensions(r io.ReadSeeker) (cfg image.Config, perPixel int64, turn int, err error) {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return cfg, 0, 0, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return cfg, 0, 0, err
	}
	perPixel = bytesPerPixel(cfg.ColorModel)
	if format == "jpeg" {
		if cfg.ColorModel != color.YCbCrModel && cfg.ColorModel != color.GrayModel {
			perPixel = 8 // four channels, or a second copy for the conversion to RGB
		}
		if !baseline(bufio.NewReader(r)) {
			perPixel += 16 // the decoder keeps four bytes for each pixel of up to four channels
		}
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return cfg, 0, 0, err
		}
	}
	head := make([]byte, 256<<10)
	n, _ := io.ReadFull(r, head)
	return cfg, perPixel, orientation(head[:n]), nil
}

func inspect(r io.ReadSeeker) (p picture, err error) {
	defer func() { // a decoder bug must cost one thumbnail, not the server
		if recover() != nil {
			err = errPicture
		}
	}()
	cfg, perPixel, turn, err := dimensions(r)
	if err != nil {
		return p, err
	}
	p.width, p.height = cfg.Width, cfg.Height
	if turn >= 5 {
		p.width, p.height = p.height, p.width
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height)*perPixel > maxDecoded {
		return p, errPicture
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return p, err
	}
	src, _, err := image.Decode(r)
	if err != nil {
		return p, err
	}
	b := src.Bounds()
	scale := min(1, float64(thumbSide)/float64(max(b.Dx(), b.Dy())))
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	dst = rotate(dst, turn)

	var buf bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&buf, dst)
	}
	p.thumb = buf.Bytes()
	return p, err
}

// baseline reports whether a JPEG certainly is not progressive. A progressive one of a few
// hundred bytes can make the decoder take a gigabyte. Anything unusual counts as progressive.
func baseline(r *bufio.Reader) bool {
	if _, err := r.Discard(2); err != nil {
		return false
	}
	for {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil || h[0] != 0xff {
			return false
		}
		size := int(binary.BigEndian.Uint16(h[2:]))
		switch m := h[1]; {
		case m == 0xc0 || m == 0xc1:
			return true
		case m == 0xc4 || m == 0xdb || m == 0xdd || m == 0xfe || m >= 0xe0 && m <= 0xef: // tables, comments, metadata
		default:
			return false
		}
		if size < 2 {
			return false
		}
		if _, err := r.Discard(size - 2); err != nil {
			return false
		}
	}
}

func bytesPerPixel(m color.Model) int64 {
	switch m {
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	case color.YCbCrModel:
		return 3
	}
	return 4
}

// rotate applies the EXIF orientation, 1 to 8.
func rotate(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(dst.Pix[dst.PixOffset(x, y):][:4], src.Pix[src.PixOffset(sx, sy):][:4])
		}
	}
	return dst
}

// orientation finds the EXIF orientation of a JPEG. Anything unexpected counts as upright.
func orientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for p := 2; p+4 <= len(b) && b[p] == 0xff; {
		size := int(binary.BigEndian.Uint16(b[p+2:]))
		if size < 2 || p+2+size > len(b) || b[p+1] == 0xda {
			return 1
		}
		if seg := b[p+4 : p+2+size]; b[p+1] == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return tiffOrientation(seg[6:])
		}
		p += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if t[0] == 'M' {
		order = binary.BigEndian
	}
	off := int64(order.Uint32(t[4:]))
	if off+2 > int64(len(t)) {
		return 1
	}
	count := int64(order.Uint16(t[off:]))
	for i := range count {
		e := off + 2 + i*12
		if e+12 > int64(len(t)) {
			return 1
		}
		if order.Uint16(t[e:]) == 0x0112 {
			if v := int(order.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
