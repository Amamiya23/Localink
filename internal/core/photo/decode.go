// Package photo decodes exchanged images for thumbnails, previews and copying.
package photo

import (
	"image"
	"io"

	_ "golang.org/x/image/webp"
)

func Decode(r io.Reader) (image.Image, error) {
	img, format, err := image.Decode(r)
	if err != nil {
		return nil, err
	}
	// x/image returns VP8's limited-range planes. Go's image.YCbCr assumes
	// full range. JPEG is already full range and VP8L returns NRGBA.
	if format == "webp" {
		switch src := img.(type) {
		case *image.YCbCr:
			expandVP8(src)
		case *image.NYCbCrA:
			expandVP8(&src.YCbCr)
		}
	}
	return img, nil
}

func expandVP8(src *image.YCbCr) {
	// BT.601 uses 16–235 for luma and 16–240 for chroma. Reuse the
	// decoder's buffers so even a full-sized photo needs no RGB copy.
	expand := func(plane []byte, span int) {
		var lut [256]byte
		for i := range lut {
			lut[i] = byte(min(255, max(0, ((i-16)*255+span/2)/span)))
		}
		for i, v := range plane {
			plane[i] = lut[v]
		}
	}
	expand(src.Y, 219)
	expand(src.Cb, 224)
	expand(src.Cr, 224)
}
