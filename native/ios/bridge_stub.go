//go:build !ios

package ios

import "localink/internal/core/mobilebridge"

func New() mobilebridge.Bridge { return nil }
