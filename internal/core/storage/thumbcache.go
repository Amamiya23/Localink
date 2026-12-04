package storage

import (
	"container/list"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const MaxThumbBytes = 64 * 1024

type ThumbCache struct {
	dir      string
	maxBytes int64

	mu      sync.Mutex
	bytes   int64
	entries map[string]*list.Element
	recent  list.List
}

type cachedThumb struct {
	hash string
	size int64
	used time.Time
}

// OpenThumbCache loads thumbnails under userDataDir/thumbs and enforces the
// byte limit immediately. A zero limit disables the cache.
func OpenThumbCache(userDataDir string, maxBytes int64) (*ThumbCache, error) {
	if maxBytes < 0 {
		return nil, errors.New("thumbnail cache limit must be nonnegative")
	}
	cache := &ThumbCache{
		dir: filepath.Join(userDataDir, "thumbs"), maxBytes: maxBytes,
		entries: make(map[string]*list.Element),
	}
	if err := os.MkdirAll(cache.dir, 0o700); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(cache.dir)
	if err != nil {
		return nil, err
	}
	var thumbs []cachedThumb
	for _, file := range files {
		hash, ok := strings.CutSuffix(file.Name(), ".webp")
		if !ok || !validThumbHash(hash) || !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		thumbs = append(thumbs, cachedThumb{hash: hash, size: info.Size(), used: info.ModTime()})
	}
	slices.SortStableFunc(thumbs, func(a, b cachedThumb) int { return a.used.Compare(b.used) })
	for _, thumb := range thumbs {
		cache.record(thumb)
	}
	if err := cache.trim(); err != nil {
		return nil, err
	}
	return cache, nil
}

func (c *ThumbCache) Get(hash string) ([]byte, error) {
	if !validThumbHash(hash) {
		return nil, errors.New("invalid thumbnail hash")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, exists := c.entries[hash]
	if !exists {
		return nil, fs.ErrNotExist
	}
	path := c.path(hash)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			c.forget(entry)
		}
		return nil, err
	}
	c.recent.MoveToFront(entry)
	now := time.Now()
	// The timestamp restores recency after restart. In-memory order is authoritative while open.
	_ = os.Chtimes(path, now, now)
	return data, nil
}

// Put stores an already encoded WebP thumbnail. An item that exceeds the
// cache's configured capacity is skipped.
func (c *ThumbCache) Put(hash string, webp []byte) error {
	if !validThumbHash(hash) {
		return errors.New("invalid thumbnail hash")
	}
	if len(webp) > MaxThumbBytes {
		return fmt.Errorf("thumbnail exceeds %d bytes", MaxThumbBytes)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maxBytes == 0 || int64(len(webp)) > c.maxBytes {
		return nil
	}
	tmp, err := os.CreateTemp(c.dir, ".thumb-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(webp)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), c.path(hash)); err != nil {
		return err
	}
	c.record(cachedThumb{hash: hash, size: int64(len(webp))})
	return c.trim()
}

func (c *ThumbCache) Resize(maxBytes int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxBytes = max(0, maxBytes)
	return c.trim()
}

func (c *ThumbCache) Size() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}

func (c *ThumbCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	limit := c.maxBytes
	c.maxBytes = 0
	err := c.trim()
	c.maxBytes = limit
	return err
}

func validThumbHash(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	return strings.IndexFunc(hash, func(r rune) bool {
		return !strings.ContainsRune("0123456789abcdef", r)
	}) == -1
}

func (c *ThumbCache) path(hash string) string { return filepath.Join(c.dir, hash+".webp") }

func (c *ThumbCache) forget(entry *list.Element) {
	thumb := entry.Value.(cachedThumb)
	c.bytes -= thumb.size
	delete(c.entries, thumb.hash)
	c.recent.Remove(entry)
}

func (c *ThumbCache) record(thumb cachedThumb) {
	if entry, exists := c.entries[thumb.hash]; exists {
		c.forget(entry)
	}
	c.entries[thumb.hash] = c.recent.PushFront(thumb)
	c.bytes += thumb.size
}

func (c *ThumbCache) trim() error {
	for c.recent.Len() > 0 && (c.bytes > c.maxBytes || c.maxBytes == 0) {
		entry := c.recent.Back()
		if err := os.Remove(c.path(entry.Value.(cachedThumb).hash)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		c.forget(entry)
	}
	return nil
}
