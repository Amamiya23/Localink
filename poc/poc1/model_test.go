package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func testFixtures(t *testing.T) fixtures {
	t.Helper()
	f, err := createFixtures(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFixturesAndGalleryGeometry(t *testing.T) {
	f := testFixtures(t)
	first, second := generateMessages(f), generateMessages(f)
	if len(first) != 1200 || !reflect.DeepEqual(first, second) {
		t.Fatal("expected 1200 deterministic messages")
	}
	var singles, pairs, triples, squares, extras bool
	heights := map[float32]bool{}
	for i, m := range first {
		if m.id != i+1 {
			t.Fatalf("message %d has id %d", i, m.id)
		}
		shown, height := 0, float32(0)
		for _, row := range m.gallery {
			if row.first != shown || row.height < 72 || row.width <= 0 {
				t.Fatalf("invalid gallery row: %+v", row)
			}
			if got := row.width*float32(row.count) + float32((row.count-1)*galleryGap); got != galleryWidth {
				t.Fatalf("gallery overflows: %v DIP", got)
			}
			shown += row.count
			height += row.height
		}
		if shown != min(len(m.photos), 4) {
			t.Fatalf("gallery displays %d of %d", shown, len(m.photos))
		}
		if shown != 0 {
			heights[height] = true
		}
		switch shown {
		case 2:
			pairs = len(m.gallery) == 1 && m.gallery[0].count == 2
		case 3:
			triples = len(m.gallery) == 1 && m.gallery[0].count == 3
		case 4:
			squares = len(m.gallery) == 2 && m.gallery[0].count == 2 && m.gallery[1].count == 2
			extras = extras || len(m.photos) > shown
		}
	}
	if rows := layoutGallery(f.photos[:1]); len(rows) == 1 {
		singles = rows[0].width == galleryWidth && rows[0].height == 268
	}
	if !singles || !pairs || !triples || !squares || !extras || len(heights) < 3 {
		t.Fatalf("missing gallery layout variant, heights=%v", heights)
	}
	m := first[0]
	if m.id != compoundID || m.body == "" || len(m.links) != 1 || len(m.codes) != 1 || m.file.state != ready {
		t.Fatalf("invalid compound fixture: %+v", m)
	}
}

func TestExtractLinksAndCodes(t *testing.T) {
	m := textMessage(1, "（https://example.com/a_(b)） https://example.org/), https://example.org/。"+
		" OTP: 123456，提取码 a7K9，验证码：654321。 Verification code=654321。"+
		" 版本 20261203；OTP 123456789；OTP code；提取码 AbCd；https:///path https://example.org/?otp=7777")
	wantLinks := []string{"https://example.com/a_(b)", "https://example.org/", "https://example.org/?otp=7777"}
	wantCodes := []string{"123456", "a7K9", "654321", "AbCd"}
	if !reflect.DeepEqual(m.links, wantLinks) || !reflect.DeepEqual(m.codes, wantCodes) {
		t.Fatalf("links = %#v, codes = %#v", m.links, m.codes)
	}
}

func TestSamplesAndDropClassification(t *testing.T) {
	f := testFixtures(t)
	for _, file := range f.files {
		info, err := os.Stat(file.path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.size || !filepath.IsAbs(file.path) {
			t.Fatalf("bad sample %q: info=%v, err=%v", file.path, info, err)
		}
	}
	for _, p := range f.photos {
		b, err := os.ReadFile(p.path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != p.width || img.Bounds().Dy() != p.height {
			t.Fatalf("bad PNG %s: %v", p.name, err)
		}
		if img.At(0, 0) == img.At(p.width/2, p.height/2) {
			t.Fatalf("PNG %s has no contrasting numeral area", p.name)
		}
	}
	if p, err := png.DecodeConfig(bytes.NewReader(trayIcon)); err != nil || p.Width != p.Height {
		t.Fatalf("invalid embedded tray PNG: %v, %v", p, err)
	}
	file, err := inspectDrop(f.files[0].path)
	if err != nil || file.file == nil || file.file.state != localRef {
		t.Fatalf("file drop: %+v, %v", file, err)
	}
	img, err := inspectDrop(f.photos[0].path)
	if err != nil || len(img.photos) != 1 || img.photos[0].state != localRef {
		t.Fatalf("image drop: %+v, %v", img, err)
	}
	if _, err := inspectDrop(filepath.Join(t.TempDir(), "missing.txt")); err == nil {
		t.Fatal("accepted missing file")
	}
}

func TestFilters(t *testing.T) {
	messages := generateMessages(testFixtures(t))
	for f, want := range map[filter]int{all: 1200, textOnly: 480, linksOnly: 121, imagesOnly: 360, filesOnly: 361} {
		indices := matchingIndices(messages, f)
		if len(indices) != want {
			t.Errorf("%s: got %d rows, want %d", filters[f], len(indices), want)
		}
		for _, index := range indices {
			if !messages[index].matches(f) {
				t.Fatalf("%s includes message %d", filters[f], index+1)
			}
		}
	}
	for _, f := range []filter{textOnly, linksOnly, filesOnly} {
		if !messages[0].matches(f) {
			t.Errorf("compound missing from %s", filters[f])
		}
	}
}

func TestURLSchemeIsHTTPOnly(t *testing.T) {
	m := textMessage(1, "ftp://example.org file:///etc/passwd javascript:alert(1)")
	if len(m.links) != 0 {
		t.Fatalf("unexpected link: %#v", m.links)
	}
}
