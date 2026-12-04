package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

// FreeSpaceBytes returns the bytes available to the current user on dir's volume.
func FreeSpaceBytes(dir string) (uint64, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(path, &available, nil, nil); err != nil {
		return 0, &os.PathError{Op: "GetDiskFreeSpaceEx", Path: dir, Err: err}
	}
	return available, nil
}
