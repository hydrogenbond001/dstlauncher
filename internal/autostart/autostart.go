// Package autostart registers the panel itself to run at system boot.
// Individual instances are not registered with the OS: the panel starts at boot
// and then launches only the instances the user flagged as auto-start, which
// keeps a single OS-level entry and lets the UI change the instance list freely.
package autostart

import (
	"errors"
	"os"
	"path/filepath"
)

// appID names the registry value / systemd unit / autostart file.
const appID = "frp-console"

// ErrUnsupported means this platform has no built-in autostart mechanism.
var ErrUnsupported = errors.New("当前系统不支持开机自启动，请手动配置")

// Command is the executable plus flags used for the boot entry.
// --no-open keeps a browser from popping up on every boot.
func Command() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}
