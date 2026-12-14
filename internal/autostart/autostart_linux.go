//go:build linux

package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Supported reports whether systemd's systemctl binary is present.
func Supported() bool {
	_, err := exec.LookPath("systemctl")
	return err == nil
}

func systemMode() bool { return os.Geteuid() == 0 }

func unitPath() string {
	if systemMode() {
		return filepath.Join("/etc/systemd/system", appID+".service")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "systemd", "user", appID+".service")
}

// Enabled reports whether a unit file exists and is enabled.
func Enabled() (bool, string, error) {
	path := unitPath()
	if path == "" {
		return false, "", fmt.Errorf("找不到 systemd 用户目录")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, "", nil
		}
		return false, "", err
	}
	cmd := ""
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ExecStart="); ok {
			cmd = v
			break
		}
	}
	return isUnitEnabled(), cmd, nil
}

func isUnitEnabled() bool {
	args := []string{"is-enabled", appID + ".service"}
	if !systemMode() {
		args = append([]string{"--user"}, args...)
	}
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return false
	}
	state := strings.TrimSpace(string(out))
	return state == "enabled" || state == "enabled-runtime" || state == "static"
}

// Enable writes the unit file and enables it.
func Enable(extra ...string) error {
	if !Supported() {
		return ErrUnsupported
	}
	exe, err := Command()
	if err != nil {
		return err
	}
	path := unitPath()
	if path == "" {
		return fmt.Errorf("找不到 systemd 目录")
	}
	root := dataRoot(extra)
	target := "multi-user.target"
	if !systemMode() {
		target = "default.target"
	}

	// Only ExecStart undergoes shell-style unquoting; WorkingDirectory must be a
	// bare absolute path, otherwise systemd marks the unit "bad-setting" and it
	// never runs at boot.
	execLine := quoteArg(exe) + " --no-open" + joinArgs(extra)
	unit := fmt.Sprintf(`[Unit]
Description=frp console panel (dstlauncher)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
%sRestart=on-failure
RestartSec=5

[Install]
WantedBy=%s
`, execLine, workingDirLine(root), target)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	args := []string{"daemon-reload"}
	if !systemMode() {
		args = append([]string{"--user"}, args...)
	}
	if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	args = []string{"enable", appID + ".service"}
	if !systemMode() {
		args = append([]string{"--user"}, args...)
	}
	if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl enable: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// dataRoot picks the --data value from the extra args so WorkingDirectory can
// mirror the panel's own layout.
func dataRoot(extra []string) string {
	for i := 0; i < len(extra)-1; i++ {
		if extra[i] == "--data" || extra[i] == "-data" {
			return extra[i+1]
		}
	}
	return ""
}

func workingDirLine(root string) string {
	if !filepath.IsAbs(root) {
		return ""
	}
	return "WorkingDirectory=" + root + "\n"
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, ` "`) {
		return `"` + s + `"`
	}
	return s
}

// Disable stops the boot entry and removes the unit file.
func Disable() error {
	if !Supported() {
		return ErrUnsupported
	}
	args := []string{"disable", appID + ".service"}
	if !systemMode() {
		args = append([]string{"--user"}, args...)
	}
	// A failed disable must not block deleting the file we own.
	_ = exec.Command("systemctl", args...).Run()
	path := unitPath()
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if !systemMode() {
		return nil
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	return nil
}

func joinArgs(args []string) string {
	out := ""
	for _, a := range args {
		out += " " + quoteArg(a)
	}
	return out
}
