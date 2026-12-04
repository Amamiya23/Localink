package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxFilenameBytes = 180

func SanitizeFilename(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.ReplaceAll(name, "..", ""), " .")
	stem, ext := filenameParts(name)
	return fitFilename(stem, ext, "")
}

// UniqueFilePath reserves an empty file using exclusive creation. The caller
// owns the reservation and must either replace it with the payload or remove it.
func UniqueFilePath(dir, name string) (string, error) {
	name = SanitizeFilename(name)
	stem, ext := filenameParts(name)
	for i := 0; ; i++ {
		path := filepath.Join(dir, name)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			if err := file.Close(); err != nil {
				return "", errors.Join(err, os.Remove(path))
			}
			return path, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		name = fitFilename(stem, ext, fmt.Sprintf(" (%d)", i+1))
	}
}

func filenameParts(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	if ext == name {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func fitFilename(stem, ext, suffix string) string {
	budget := maxFilenameBytes - len(suffix)
	ext = strings.TrimRight(truncateUTF8(ext, budget-4), " .")
	stem = strings.TrimRight(truncateUTF8(stem, budget-len(ext)), " .")
	if strings.Trim(stem, " .") == "" {
		stem = "file"
	}
	name := stem + suffix + ext
	if reservedFilename(name) {
		stem = truncateUTF8(stem, budget-len(ext)-1)
		name = "_" + stem + suffix + ext
	}
	return name
}

func reservedFilename(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
		number := base[3:]
		return number != "" && utf8.RuneCountInString(number) == 1 && strings.Contains("123456789¹²³", number)
	}
	return false
}

func truncateUTF8(s string, bytes int) string {
	if len(s) <= bytes {
		return s
	}
	for !utf8.RuneStart(s[bytes]) {
		bytes--
	}
	return s[:bytes]
}
