// Package sharequeue reads the versioned App Group manifests written by Swift.
package sharequeue

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"localink/internal/core/mobilebridge"
)

const (
	manifestName = "pending.json"
	maxManifest  = 2 << 20
	maxStaged    = 20 << 20
	expiry       = 24 * time.Hour
)

type manifest struct {
	Version int          `json:"version"`
	Text    string       `json:"text"`
	Files   []attachment `json:"files"`
}

type attachment struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	MIME    string `json:"mime"`
	Size    int64  `json:"size"`
	Path    string `json:"path,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Locator string `json:"locator,omitempty"`
}

// Consume returns each valid entry once. Staged files remain available for
// the current handoff and are removed by TTL if not picked up by the app.
func Consume(root string) ([]mobilebridge.SharePayload, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var dirs []fs.FileInfo
	for _, entry := range entries {
		if entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				dirs = append(dirs, info)
			}
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool {
		return dirs[i].ModTime().Before(dirs[j].ModTime())
	})
	var payloads []mobilebridge.SharePayload
	var problems error
	cutoff := time.Now().Add(-expiry)
	for _, dir := range dirs {
		path := filepath.Join(root, dir.Name())
		if dir.ModTime().Before(cutoff) {
			problems = errors.Join(problems, os.RemoveAll(path))
			continue
		}
		manifest := filepath.Join(path, manifestName)
		item, err := readEntry(path, manifest)
		if errors.Is(err, fs.ErrNotExist) {
			continue // Swift has yet to publish the manifest or it was consumed.
		}
		if err != nil {
			problems = errors.Join(problems, err, os.RemoveAll(path))
			continue
		}
		if err := os.Remove(manifest); err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		payloads = append(payloads, item)
		if len(item.Files) == 1 && item.Files[0].Temporary {
			// Removing the manifest changes the directory timestamp. Keep the
			// expiry tied to the original share instead of the consumption time.
			problems = errors.Join(problems, os.Chtimes(path, dir.ModTime(), dir.ModTime()))
		} else {
			problems = errors.Join(problems, os.Remove(path))
		}
	}
	return payloads, problems
}

func readEntry(dir, path string) (mobilebridge.SharePayload, error) {
	file, err := os.Open(path)
	if err != nil {
		return mobilebridge.SharePayload{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxManifest+1))
	if err != nil {
		return mobilebridge.SharePayload{}, err
	}
	if len(raw) > maxManifest {
		return mobilebridge.SharePayload{}, errors.New("iOS share manifest exceeds the size limit")
	}
	return parse(dir, raw)
}

func parse(dir string, raw []byte) (mobilebridge.SharePayload, error) {
	var entry manifest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entry); err != nil {
		return mobilebridge.SharePayload{}, fmt.Errorf("invalid iOS share manifest: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return mobilebridge.SharePayload{}, errors.New("unexpected data after iOS share manifest")
	}
	if entry.Version != 1 || (strings.TrimSpace(entry.Text) == "" && len(entry.Files) == 0) ||
		len(entry.Text) > 1<<20 {
		return mobilebridge.SharePayload{}, errors.New("invalid iOS share manifest version or content")
	}
	payload := mobilebridge.SharePayload{Text: entry.Text}
	for _, file := range entry.Files {
		ref := mobilebridge.NativeFileRef{Name: file.Name, MIME: file.MIME}
		if file.Size < 0 || strings.TrimSpace(file.Name) == "" || file.MIME == "" {
			return mobilebridge.SharePayload{}, errors.New("invalid iOS share attachment metadata")
		}
		switch file.Kind {
		case "staged":
			if len(entry.Files) != 1 || file.Size > maxStaged || !filepath.IsLocal(file.Path) ||
				file.Path != filepath.Base(file.Path) || strings.ContainsAny(file.Path, `/\:`) ||
				file.Path == "." || file.Path == manifestName || file.Locator != "" {
				return mobilebridge.SharePayload{}, errors.New("invalid staged iOS share attachment")
			}
			ref.Locator = filepath.Join(dir, file.Path)
			ref.Temporary = true
			if err := validateStaged(ref.Locator, file.Size, file.SHA256); err != nil {
				return mobilebridge.SharePayload{}, fmt.Errorf("unreadable iOS share attachment: %v", err)
			}
		case "bookmark":
			encoded, ok := strings.CutPrefix(file.Locator, "bookmark://")
			key, err := base64.StdEncoding.DecodeString(encoded)
			if !ok || err != nil || len(key) == 0 || file.Path != "" || file.SHA256 != "" {
				return mobilebridge.SharePayload{}, errors.New("invalid bookmark for iOS share attachment")
			}
			ref.Locator = file.Locator
		default:
			return mobilebridge.SharePayload{}, errors.New("unknown iOS share attachment type")
		}
		payload.Files = append(payload.Files, ref)
	}
	return payload, nil
}

func validateStaged(path string, size int64, expected string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != size || len(expected) != sha256.Size*2 {
		return errors.New("staged file size or SHA-256 is invalid")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("staged file changed")
	}
	return nil
}
