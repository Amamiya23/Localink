//go:build !android

package android

import (
	"context"
	"localink/internal/core/mobilebridge"
	"localink/internal/platform"
)

func New() mobilebridge.Bridge { return nil }

func DeviceName(context.Context) (string, error)                      { return "", nil }
func NetworkInterfaces(context.Context) ([]platform.Interface, error) { return nil, nil }

func AcquireMulticast(context.Context) error { return nil }
func ReleaseMulticast(context.Context) error { return nil }
