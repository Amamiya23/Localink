package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

// Only the UI thread owns entries and their mount counts. A virtual row may
// disappear while its decode is queued, or remount before the result arrives.
type galleryCache struct {
	entries []*galleryEntry // most recently mounted first
	loading *galleryEntry
}

type galleryEntry struct {
	att    storage.Attachment
	pixels int
	image  *ui.Signal[*ui.Bitmap]
	mounts int
	done   bool
}

func (a *App) galleryImage(att storage.Attachment, pixels int) *ui.Signal[*ui.Bitmap] {
	c := &a.galleryCache
	var entry *galleryEntry
	for i, e := range c.entries {
		if e.att.AttID == att.AttID && e.att.ThumbHash == att.ThumbHash && e.pixels == pixels &&
			e.att.Local.State == att.Local.State && e.att.Local.Locator == att.Local.Locator && e.att.Local.FileID == att.Local.FileID {
			entry = e
			copy(c.entries[1:i+1], c.entries[:i])
			c.entries[0] = entry
			break
		}
	}
	if entry == nil {
		entry = &galleryEntry{att: att, pixels: pixels, image: ui.NewSignal[*ui.Bitmap](nil)}
		c.entries = slices.Insert(c.entries, 0, entry)
	}
	entry.mounts++
	ui.OnCleanup(func() {
		entry.mounts--
		c.trim()
	})
	a.loadNextGalleryImage()
	return entry.image
}

// Keep a small back-scroll window. Unmounted requests that haven't started
// are removed immediately, so fast scrolling never builds a decode backlog.
func (c *galleryCache) trim() {
	remaining, slots := 6<<20, 24
	c.entries = slices.DeleteFunc(c.entries, func(e *galleryEntry) bool {
		if e.mounts > 0 || e == c.loading {
			return false
		}
		img := e.image.Peek()
		if img == nil {
			return true
		}
		w, h := img.Size()
		remaining -= 4 * w * h
		slots--
		return remaining < 0 || slots < 0
	})
}

func (a *App) loadNextGalleryImage() {
	c := &a.galleryCache
	if c.loading != nil {
		return
	}
	// Start in mount order so the first visible rows precede overscan rows.
	for _, e := range slices.Backward(c.entries) {
		if e.done {
			continue
		}
		c.loading = e
		a.run(func() {
			img := a.loadGalleryBitmap(e.att, e.pixels)
			a.main(func() {
				e.done = true
				e.image.Set(img)
				c.loading = nil
				c.trim()
				a.loadNextGalleryImage()
			})
		})
		return
	}
}
