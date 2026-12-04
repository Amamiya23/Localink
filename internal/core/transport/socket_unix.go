//go:build darwin || linux

package transport

import (
	"errors"
	"syscall"
)

const (
	connectionRefused = syscall.ECONNREFUSED
	connectionReset   = syscall.ECONNRESET
)

func preferredPortUnavailable(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }
