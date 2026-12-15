package desktop

import (
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"localink/internal/memtrace"
)

func TestPreviewMemoryTrace(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "large."+format)
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			var encode func(io.Writer, image.Image) error
			if format == "png" {
				encode = png.Encode
			} else {
				encode = func(w io.Writer, img image.Image) error { return jpeg.Encode(w, img, nil) }
			}
			err = encode(file, image.NewRGBA(image.Rect(0, 0, 4000, 3000)))
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("write test image: %v, %v", err, closeErr)
			}

			app := New(nil)
			t.Cleanup(app.Close)
			runtime.GC()
			tracePath := filepath.Join(dir, "trace.jsonl")
			stop, err := memtrace.Start(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			bitmap := app.localPreviewPhoto(path)
			stop()
			if bitmap == nil {
				t.Fatal("preview did not decode")
			}
			data, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			// Full-size PNG decoding used to allocate 48 MB before scaling.
			if w, h := bitmap.Size(); w != 2048 || h != 1536 {
				t.Fatalf("unexpected preview size %dx%d", w, h)
			}
			decodeEvent := "photo-decoded"
			if format == "png" {
				decodeEvent = "png-scaled"
			}
			for _, event := range []string{"preview-decode-start", decodeEvent, "preview-bitmap"} {
				if !strings.Contains(string(data), `"event":"`+event+`"`) {
					t.Errorf("missing trace event %q", event)
				}
			}
			t.Logf("preview trace\n%s", data)
		})
	}
}
