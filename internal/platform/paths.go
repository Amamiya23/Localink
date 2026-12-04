package platform

import (
	"os"
	"path/filepath"
)

func DefaultReceiveDir() string {
	return filepath.Join(downloadsDir(), "Localink")
}

func DefaultDisplayName() string {
	if name, err := os.Hostname(); err == nil && name != "" {
		return name
	}
	return "Localink Device"
}
