package transfer

import (
	"errors"

	"golang.org/x/sys/windows"
)

func differentVolume(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }
