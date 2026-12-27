package web

import (
	"debug/elf"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// steamcmdInterp returns the ELF interpreter declared by the bundled 32-bit
// steamcmd binary (linux32/steamcmd), or "" when it cannot be read.
func steamcmdInterp(dir string) string {
	f, err := elf.Open(filepath.Join(dir, "linux32", "steamcmd"))
	if err != nil {
		return ""
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		r := p.Open()
		buf := make([]byte, p.Filesz)
		if _, err := io.ReadFull(r, buf); err != nil {
			return ""
		}
		return strings.TrimRight(string(buf), "\x00")
	}
	return ""
}

// loaderMissing reports whether the interpreter path does not exist on disk.
func loaderMissing(interp string) bool {
	if interp == "" {
		return false
	}
	_, err := os.Stat(interp)
	return err != nil
}

// steamcmdMissingLoader tells whether the bundled steamcmd needs a 32-bit
// dynamic loader this host does not have. On 64-bit Linux without 32-bit
// runtime libraries steamcmd.sh dies with "cannot execute: required file not
// found" (exit status 127); catching it up front turns that into a fixable hint.
func steamcmdMissingLoader(dir string) (string, bool) {
	interp := steamcmdInterp(dir)
	if !loaderMissing(interp) {
		return "", false
	}
	return interp, true
}

// osReleaseIDs extracts ID and ID_LIKE tokens from /etc/os-release content.
func osReleaseIDs(text string) []string {
	var ids []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		for _, key := range []string{"ID=", "ID_LIKE="} {
			if strings.HasPrefix(line, key) {
				v := strings.Trim(strings.TrimPrefix(line, key), "\"'")
				ids = append(ids, strings.Fields(v)...)
			}
		}
	}
	return ids
}

// steamLibHint picks the 32-bit runtime install command for this distro.
func steamLibHint(ids []string) string {
	has := func(names ...string) bool {
		for _, id := range ids {
			for _, n := range names {
				if id == n {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("debian", "ubuntu", "linuxmint", "pop", "deepin", "kali"):
		return "sudo dpkg --add-architecture i386 && sudo apt-get update && sudo apt-get install -y libc6:i386 libstdc++6:i386"
	case has("fedora", "rhel", "centos", "rocky", "almalinux", "ol"):
		return "sudo dnf install -y glibc.i686 libstdc++.i686"
	case has("arch", "manjaro", "endeavouros"):
		return "sudo pacman -S --needed lib32-glibc lib32-gcc-libs"
	case has("opensuse", "opensuse-leap", "opensuse-tumbleweed", "sles", "suse"):
		return "sudo zypper install -y glibc-32bit libstdc++6-32bit"
	case has("alpine"):
		return "Alpine 不是 glibc 发行版，SteamCMD 需要 32 位 glibc；建议改用 Debian/Ubuntu 宿主（或先 apk add gcompat libstdc++ 再试）"
	default:
		return "Debian/Ubuntu: sudo apt-get install -y libc6:i386 libstdc++6:i386；Fedora/RHEL: sudo dnf install -y glibc.i686 libstdc++.i686；Arch: sudo pacman -S lib32-glibc lib32-gcc-libs"
	}
}

// steamMissingLoaderHint is the actionable error shown when the loader is absent.
func steamMissingLoaderHint(interp string) string {
	raw, _ := os.ReadFile("/etc/os-release")
	hint := steamLibHint(osReleaseIDs(string(raw)))
	return fmt.Sprintf("steamcmd 无法运行：缺少 32 位动态链接器 %s（SteamCMD 是 32 位程序）。请安装 32 位运行库：%s；装好后重新点「更新服务端」", interp, hint)
}
