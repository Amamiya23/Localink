package storage

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/zeebo/blake3"
)

const fingerprintChunk = 64 * 1024

func QuickFingerprintFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("quick fingerprint requires a regular file: %s", path)
	}
	return QuickFingerprintReader(f, info.Size(), info.ModTime().UnixNano())
}

func QuickFingerprintReader(r io.ReaderAt, size, mtimeNS int64) (string, error) {
	if size < 0 {
		return "", fmt.Errorf("invalid file size %d", size)
	}
	hash := blake3.New()
	if size <= 3*fingerprintChunk {
		if err := hashRange(hash, r, 0, size); err != nil {
			return "", err
		}
	} else {
		var header [16]byte
		binary.BigEndian.PutUint64(header[:8], uint64(size))
		binary.BigEndian.PutUint64(header[8:], uint64(mtimeNS))
		_, _ = hash.Write(header[:])
		for _, offset := range []int64{0, (size - fingerprintChunk) / 2, size - fingerprintChunk} {
			if err := hashRange(hash, r, offset, fingerprintChunk); err != nil {
				return "", err
			}
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func hashRange(dst io.Writer, src io.ReaderAt, offset, size int64) error {
	n, err := io.Copy(dst, io.NewSectionReader(src, offset, size))
	if err != nil {
		return err
	}
	if n != size {
		return io.ErrUnexpectedEOF
	}
	return nil
}
