//go:build !android && !ios

package platform

func CurrentDeviceType() string { return "desktop" }
