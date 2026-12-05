package components

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

func TestPhotoSizePreservesImageProportions(t *testing.T) {
	for _, size := range [][2]int64{{4000, 2000}, {2000, 4000}, {5000, 100}, {100, 5000}, {1000, 1000}} {
		width, height := size[0], size[1]
		w, h := PhotoSize(storage.Attachment{Width: &width, Height: &height}, nil, 300, 240)
		if w > 300.01 || h > 240.01 || math.Abs(float64(w/h)-float64(width)/float64(height)) > .001 {
			t.Fatalf("image %dx%d rendered as %fx%f", width, height, w, h)
		}
	}
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 60, 120)))
	w, h := PhotoSize(storage.Attachment{}, bitmap, 300, 240)
	if w != 120 || h != 240 {
		t.Fatalf("image without metadata rendered as %fx%f", w, h)
	}
}

func TestPhotoBitmapBounds(t *testing.T) {
	for _, sizes := range [][4]int{{4000, 3000, 2048, 1536}, {3000, 4000, 1536, 2048}, {200, 100, 200, 100}} {
		img := image.NewYCbCr(image.Rect(0, 0, sizes[0], sizes[1]), image.YCbCrSubsampleRatio420)
		w, h := ui.ImageSize(PhotoBitmap(img, PreviewBitmapEdge))
		if w != float32(sizes[2]) || h != float32(sizes[3]) {
			t.Errorf("preview of %dx%d is %gx%g, want %dx%d", sizes[0], sizes[1], w, h, sizes[2], sizes[3])
		}
	}
}

func BenchmarkPreviewBitmap(b *testing.B) {
	img := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	b.Run("original", func(b *testing.B) {
		for b.Loop() {
			ui.NewBitmap(img)
		}
	})
	b.Run("scaled", func(b *testing.B) {
		for b.Loop() {
			PhotoBitmap(img, PreviewBitmapEdge)
		}
	})
}
