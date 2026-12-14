//go:build !windows && !linux

package autostart

// Supported reports no built-in mechanism on other platforms.
func Supported() bool { return false }

// Enabled always reports disabled on unsupported platforms.
func Enabled() (bool, string, error) { return false, "", ErrUnsupported }

// Enable is unavailable on unsupported platforms.
func Enable(extra ...string) error { return ErrUnsupported }

// Disable is unavailable on unsupported platforms.
func Disable() error { return ErrUnsupported }
