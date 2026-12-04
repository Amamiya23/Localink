//go:build !windows

package discovery

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func socketOptions(_, _ string, raw syscall.RawConn) error {
	var optErr error
	if err := raw.Control(func(fd uintptr) {
		for _, opt := range []int{unix.SO_REUSEADDR, unix.SO_REUSEPORT, unix.SO_BROADCAST} {
			if optErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, opt, 1); optErr != nil {
				return
			}
		}
	}); err != nil {
		return err
	}
	return optErr
}
