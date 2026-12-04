//go:build darwin || linux

package platform

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// FileID returns the filesystem device number and inode number.
func FileID(path string) (string, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return "", &os.PathError{Op: "stat", Path: path, Err: err}
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}
