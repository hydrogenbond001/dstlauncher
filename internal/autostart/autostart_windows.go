//go:build windows

package autostart

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// Supported reports that the HKCU Run key is available on Windows.
func Supported() bool { return true }

// Enabled reports whether the panel is registered for the current user.
func Enabled() (bool, string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return false, "", nil
		}
		return false, "", err
	}
	defer k.Close()
	cmd, _, err := k.GetStringValue(appID)
	if err == registry.ErrNotExist {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, cmd, nil
}

// Enable writes the Run value so Windows launches the panel at logon.
func Enable(extra ...string) error {
	exe, err := Command()
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(appID, quoteExe(exe)+" --no-open"+joinArgs(extra))
}

// Disable removes the Run value; a missing key is not an error.
func Disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(appID); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

func quoteExe(exe string) string { return `"` + exe + `"` }

// joinArgs quotes values holding spaces, which Windows paths often do.
func joinArgs(args []string) string {
	out := ""
	for _, a := range args {
		if strings.Contains(a, " ") {
			out += ` "` + a + `"`
			continue
		}
		out += " " + a
	}
	return out
}
