//go:build darwin || linux

package platform

import (
	"os"

	"golang.org/x/sys/unix"
)

// FreeSpaceBytes returns the bytes available to an unprivileged user on dir's volume.
func FreeSpaceBytes(dir string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
