package transport

import (
	"errors"

	"golang.org/x/sys/windows"
)

const (
	connectionRefused = windows.WSAECONNREFUSED
	connectionReset   = windows.WSAECONNRESET
)

func preferredPortUnavailable(err error) bool {
	// An excluded or exclusively bound Windows port can return WSAEACCES.
	return errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, windows.WSAEACCES)
}
