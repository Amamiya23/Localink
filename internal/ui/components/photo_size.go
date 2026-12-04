package components

import (
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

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
