package desktop

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	"localink/internal/ui/theme"
)

// Toggling hover feedback on wheel start and stop used to blank and decode every photo again.
func TestGalleryScrollKeepsVisiblePhoto(t *testing.T) {
	a := testApp(t, testEngine(t, "电脑"))
	a.page = "phone"
	f := a.feed()
	f.loaded = true
	path := filepath.Join(t.TempDir(), "screen.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	w, h := int64(1600), int64(800)
	for i := range 12 {
		id := fmt.Sprint(i)
		att := storage.Attachment{AttID: id, FileName: id + ".png", Width: &w, Height: &h, MIMEType: "image/png", Local: storage.AttachmentLocal{State: storage.Ready, Locator: path}}
		f.cards = append(f.cards, card{Message: storage.Message{MsgID: id, OriginDeviceID: "phone", MsgType: storage.MessageMediaGroup}, files: []storage.Attachment{att}})
	}
	var jobs []func()
	a.run = func(fn func()) { jobs = append(jobs, fn) }
	p := theme.Resolve(theme.Light, false)
	v := ui.NewTester(func() { a.timeline(p, f) }, 800, 580)
	drain := func() int {
		n := 0
		for len(jobs) > 0 {
			job := jobs[0]
			jobs = jobs[1:]
			job()
			n++
		}
		v.Frame()
		return n
	}
	drain()
	v.Advance(time.Second)
	drain()
	sample := func() uint8 {
		r := mustVisible(t, v, "预览 1.png")
		return v.Image().RGBAAt(int(r.Center().X), int(r.Center().Y)).R
	}
	if sample() != 0 {
		t.Fatal("initial photo missing")
	}
	for _, dy := range []float32{32, -32, 32, -32} {
		v.Scroll(ui.Point{X: 220, Y: 240}, 0, dy)
		if sample() != 0 {
			t.Fatal("visible photo disappeared on wheel input")
		}
		drain()
		v.Advance(220 * time.Millisecond)
		if sample() != 0 {
			t.Fatal("visible photo disappeared when hover resumed")
		}
		drain()
	}
	// Return before the worker finishes. Skipped rows must not stay queued.
	for range 6 {
		v.Scroll(ui.Point{X: 220, Y: 240}, 0, 380)
		v.Advance(250 * time.Millisecond)
	}
	if f.scroll.Y() < 1200 || len(jobs) == 0 {
		t.Fatal("did not scroll into unloaded images")
	}
	for range 6 {
		v.Scroll(ui.Point{X: 220, Y: 240}, 0, -380)
		v.Advance(250 * time.Millisecond)
	}
	if sample() != 0 {
		t.Fatal("returning to a recent photo required another decode")
	}
	if n := drain(); n > 1 {
		t.Fatalf("decoded stale rows after scrolling back: %d jobs", n)
	}

	// Scrolling through high-DPI originals must not retain the entire history.
	v.SetScale(2)
	v.Frame()
	drain()
	for range 10 {
		v.Scroll(ui.Point{X: 220, Y: 240}, 0, 320)
		v.Advance(250 * time.Millisecond)
		drain()
	}
	var idleBytes int
	for _, e := range a.galleryCache.entries {
		if e.mounts == 0 {
			w, h := e.image.Peek().Size()
			idleBytes += 4 * w * h
		}
	}
	if idleBytes == 0 || idleBytes > 6<<20 {
		t.Fatalf("unexpected offscreen bitmap retention: %d bytes", idleBytes)
	}
}
