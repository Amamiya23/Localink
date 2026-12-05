package components

import (
	"image"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"localink/internal/core/storage"
)

const (
	GalleryPhotoHeight = 240
	GalleryBitmapEdge  = 2 * GalleryPhotoHeight
	PreviewBitmapEdge  = 2048
)

// PhotoBitmap scales before MyGo converts the image to its rendering format.
func PhotoBitmap(img image.Image, maxEdge int) *ui.Bitmap {
	return ui.NewBitmap(ScalePhoto(img, maxEdge))
}

// ScalePhoto returns a display-sized image without converting the original to RGBA.
func ScalePhoto(img image.Image, maxEdge int) image.Image {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	longEdge := max(width, height)
	if longEdge <= maxEdge {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, width*maxEdge/longEdge), max(1, height*maxEdge/longEdge)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, bounds, draw.Src, nil)
	return dst
}

// PhotoSize fits a complete image inside the message's available space.
func PhotoSize(att storage.Attachment, bitmap *ui.Bitmap, maxWidth, maxHeight float32) (float32, float32) {
	width, height := float32(0), float32(0)
	if att.Width != nil && att.Height != nil && *att.Width > 0 && *att.Height > 0 {
		width, height = float32(*att.Width), float32(*att.Height)
	} else if bitmap != nil {
		width, height = ui.ImageSize(bitmap)
	}
	if width <= 0 || height <= 0 {
		return maxWidth, min(maxHeight, maxWidth*.7)
	}
	scale := min(maxWidth/width, maxHeight/height)
	return width * scale, height * scale
}
