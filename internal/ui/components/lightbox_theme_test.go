package components

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

// Preview previously forced a dark surface even when the window was light.
func TestLightboxFollowsWindowTheme(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 180, 360))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(img)
	for _, mode := range []string{theme.Light, theme.Dark} {
		p := theme.Resolve(mode, false)
		var l Lightbox
		l.Open([]Photo{{ID: "a", Name: "1000072343.jpg"}, {ID: "b", Name: "photo.jpg"}}, 0)
		v := ui.NewTester(func() {
			ui.Current().SetTheme(p.Widgets())
			l.Draw(PhotoActions{Image: func(Photo) PhotoFrame { return PhotoFrame{Bitmap: bitmap} }})
		}, 800, 580)
		frame := v.Image()
		if got := frame.RGBAAt(120, 150); got.R != p.Canvas().R {
			t.Fatalf("%s canvas: %v", mode, got)
		}
		if got := frame.RGBAAt(400, 290); got != (color.RGBA{255, 255, 255, 255}) {
			t.Fatalf("%s bitmap tinted: %v", mode, got)
		}
	}
}
