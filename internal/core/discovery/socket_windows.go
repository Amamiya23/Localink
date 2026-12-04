package discovery

import (
	"syscall"

	"golang.org/x/sys/windows"
)

func socketOptions(_, _ string, raw syscall.RawConn) error {
	var optErr error
	if err := raw.Control(func(fd uintptr) {
		s := windows.Handle(fd)
		optErr = windows.SetsockoptInt(s, windows.SOL_SOCKET, windows.SO_REUSEADDR, 1)
		if optErr == nil {
			optErr = windows.SetsockoptInt(s, windows.SOL_SOCKET, windows.SO_BROADCAST, 1)
		}
	}); err != nil {
		return err
	}
	return optErr
}
