package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zeebo/blake3"
)

func TestQuickFingerprint(t *testing.T) {
	const chunk = 65536
	data := make([]byte, 5*chunk+1)
	for i := range data {
		data[i] = byte(i % 251)
	}
	small := data[:3*chunk]
	if got, err := QuickFingerprintReader(bytes.NewReader(small), int64(len(small)), 9); err != nil || got != fmt.Sprintf("%x", blake3.Sum256(small)) {
		t.Fatalf("192 KiB fingerprint: %s, %v", got, err)
	}
	mtime := int64(-1234)
	var input bytes.Buffer
	_ = binary.Write(&input, binary.BigEndian, uint64(len(data)))
	_ = binary.Write(&input, binary.BigEndian, mtime)
	input.Write(data[:chunk])
	start := (len(data) - chunk) / 2
	input.Write(data[start : start+chunk])
	input.Write(data[len(data)-chunk:])
	want := fmt.Sprintf("%x", blake3.Sum256(input.Bytes()))
	if got, err := QuickFingerprintReader(bytes.NewReader(data), int64(len(data)), mtime); err != nil || got != want {
		t.Fatalf("sampled fingerprint: %s, %v; want %s", got, err, want)
	}
	if _, err := QuickFingerprintReader(bytes.NewReader(small), int64(len(data)), mtime); err != io.ErrUnexpectedEOF {
		t.Fatalf("short input: %v", err)
	}
	path := filepath.Join(t.TempDir(), "fingerprint.dat")
	if err := os.WriteFile(path, small, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := QuickFingerprintFile(path); err != nil || got != fmt.Sprintf("%x", blake3.Sum256(small)) {
		t.Fatalf("fingerprint file: %s, %v", got, err)
	}
}

func TestSanitizeAndReserveFilename(t *testing.T) {
	for name, want := range map[string]string{
		`../子目录\坏:名?.txt`: "_子目录_坏_名_.txt",
		"cOn.txt":         "_cOn.txt", "LPT9": "_LPT9", "COM1 .txt": "_COM1.txt",
		"AUX.tar.gz": "_AUX.tar.gz", "..": "file", ".gitignore": ".gitignore",
		"control\x00\x1f.txt": "control__.txt", "name.txt. ": "name.txt",
	} {
		if got := SanitizeFilename(name); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", name, got, want)
		}
	}
	long := strings.Repeat("文件", 60) + ".pdf"
	clean := SanitizeFilename(long)
	if len(clean) > 180 || !utf8.ValidString(clean) || filepath.Ext(clean) != ".pdf" {
		t.Fatalf("long filename: %q (%d bytes)", clean, len(clean))
	}
	dir := t.TempDir()
	file := filepath.Join(dir, clean)
	if err := os.WriteFile(file, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		path, err := UniqueFilePath(dir, long)
		name := filepath.Base(path)
		if err != nil || !strings.HasSuffix(name, fmt.Sprintf(" (%d).pdf", i)) || len(name) > 180 || !utf8.ValidString(name) {
			t.Fatalf("reservation: %q, %v", name, err)
		}
		if info, err := os.Stat(path); err != nil || info.Size() != 0 {
			t.Fatalf("reservation missing or nonempty: %v", err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "existing" {
		t.Fatalf("existing file changed: %q, %v", got, err)
	}
}

func TestThumbCacheLRU(t *testing.T) {
	dir := t.TempDir()
	cache, err := OpenThumbCache(dir, 8)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	for hash, data := range map[string]string{a: "1111", b: "2222"} {
		if err := cache.Put(hash, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := cache.Get(a); err != nil || string(got) != "1111" {
		t.Fatalf("cache hit: %q, %v", got, err)
	}
	if err := cache.Put(c, []byte("3333")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "thumbs", b+".webp")); !os.IsNotExist(err) {
		t.Fatalf("least recently used thumbnail still exists: %v", err)
	}
	if err := cache.Put("../invalid", []byte("x")); err == nil {
		t.Fatal("accepted a hash containing a path separator")
	}
	if err := cache.Put(a, make([]byte, MaxThumbBytes+1)); err == nil {
		t.Fatal("accepted oversized thumbnail")
	}
	reopened, err := OpenThumbCache(dir, 8)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := reopened.Get(c); err != nil || string(data) != "3333" {
		t.Fatalf("reopened thumbnail: %q, %v", data, err)
	}
	if err := reopened.Put(c, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if data, err := reopened.Get(c); err != nil || string(data) != "new" {
		t.Fatalf("replacement thumbnail: %q, %v", data, err)
	}
}
