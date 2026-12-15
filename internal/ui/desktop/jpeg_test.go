package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
)

func TestGalleryUsesCachedJPEG(t *testing.T) {
	e, _, peer := testPair(t)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	messages, err := e.SendFiles(t.Context(), peer, []string{path})
	if err != nil || len(messages) != 1 {
		t.Fatalf("send file: %v, %v", messages, err)
	}
	files, err := e.ListAttachments(t.Context(), messages[0].MsgID)
	if err != nil || len(files) != 1 || files[0].ThumbHash == "" {
		t.Fatalf("load cached attachment: %v, %v", files, err)
	}
	app := New(e)
	t.Cleanup(app.Close)
	if bitmap := app.loadGalleryBitmap(files[0], 320); bitmap == nil {
		t.Fatal("gallery bitmap missing")
	} else if w, h := ui.ImageSize(bitmap); w != 320 || h != 240 {
		t.Fatalf("gallery decoded the original instead of using the cached thumbnail: %g×%g", w, h)
	}
	// A 2× display used to stretch the wire thumbnail even with a local original.
	var pixels int
	v := ui.NewTester(func() {
		ui.Effect(func() { pixels = components.GalleryPixels(files[0], 400) })
	}, 400, 300)
	v.SetScale(2)
	v.Frame()
	if bitmap := app.loadGalleryBitmap(files[0], pixels); bitmap == nil {
		t.Fatal("high-DPI gallery bitmap missing")
	} else if w, h := ui.ImageSize(bitmap); w != 640 || h != 480 {
		t.Fatalf("high-DPI gallery stretched a %g×%g bitmap", w, h)
	}

	// Insert APP1 before the JPEG body. The TIFF IFD contains Orientation=6.
	header := []byte{0xff, 0xd8, 0xff, 0xe1, 0, 30, 'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0}
	if err := os.WriteFile(path, append(header, encoded.Bytes()[2:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	if bitmap := app.loadGalleryBitmap(files[0], 320); bitmap == nil {
		t.Fatal("rotated gallery bitmap missing")
	} else if w, h := ui.ImageSize(bitmap); w != 360 || h != 480 {
		t.Fatalf("EXIF orientation was not applied to the scaled bitmap: %g×%g", w, h)
	}
}

func TestOrientPhotoPreservesMirroredPixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(4, 7, 6, 8))
	img.SetRGBA(4, 7, color.RGBA{R: 255, A: 255})
	img.SetRGBA(5, 7, color.RGBA{B: 255, A: 255})
	flipped := orientPhoto(img, 2)
	if flipped.At(0, 0) != img.At(5, 7) || flipped.At(1, 0) != img.At(4, 7) {
		t.Fatal("the mirrored image pixels are out of order")
	}
}
