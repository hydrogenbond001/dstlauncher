package dst

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// workshopApp is the app id that owns Don't Starve Together workshop items.
const workshopApp = "322330"

var vdfPairRe = regexp.MustCompile(`(?m)^\s*"([^"]+)"\s+"([^"]*)"`)

// ModCandidates lists every directory the game may load a workshop mod from.
// The panel used to look at exactly two paths, which produced "未下载" for mods
// that were in fact loaded by the server (different steamcmd dir, a second
// Steam library, or a symlinked mods folder).
func ModCandidates(installRoot, steamCmdDir, id string) []string {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, seen := range out {
			if seen == p {
				return
			}
		}
		out = append(out, p)
	}
	if root := strings.TrimSpace(installRoot); root != "" {
		add(filepath.Join(root, "mods", "workshop-"+id))
	}
	for _, sa := range steamappsDirs(installRoot, steamCmdDir) {
		add(filepath.Join(sa, "workshop", "content", workshopApp, id))
	}
	return out
}

// steamappsDirs collects steamapps directories from the given hints, the
// library manifest, and the usual install prefixes.
func steamappsDirs(installRoot, steamCmdDir string) []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, seen := range out {
			if seen == p {
				return
			}
		}
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return
		}
		out = append(out, p)
	}

	if dir := strings.TrimSpace(steamCmdDir); dir != "" {
		add(filepath.Join(dir, "steamapps"))
		add(dir)
		// steamcmd.sh is often unpacked inside the Steam root (…/Steam/steamcmd).
		if parent := filepath.Dir(filepath.Clean(dir)); parent != "" && parent != dir {
			add(filepath.Join(parent, "steamapps"))
		}
	}
	// <steam>/steamapps/common/<game> -> walk up to the steamapps ancestor.
	if root := strings.TrimSpace(installRoot); root != "" {
		for p := filepath.Dir(root); p != "" && p != filepath.Dir(p); p = filepath.Dir(p) {
			if strings.EqualFold(filepath.Base(p), "steamapps") {
				add(p)
				break
			}
		}
	}
	for _, sa := range out {
		for _, lib := range libraryFolders(sa) {
			add(filepath.Join(lib, "steamapps"))
			add(lib)
		}
	}
	for _, dir := range defaultSteamAppsDirs() {
		add(dir)
	}
	return out
}

// libraryFolders reads extra Steam library paths from libraryfolders.vdf.
// Steam writes two shapes: the modern nested form ("path" "<dir>") and the
// older flat form ("1" "<dir>"), so any quoted value that looks like a path is
// accepted.
func libraryFolders(steamappsDir string) []string {
	var out []string
	seen := map[string]bool{}
	collect := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		p = strings.ReplaceAll(p, `\\`, string(os.PathSeparator))
		p = strings.ReplaceAll(p, "/", string(os.PathSeparator))
		p = strings.ReplaceAll(p, "%space%", " ")
		if !looksLikePath(p) {
			return
		}
		p = filepath.Clean(p)
		if filepath.Base(p) == "steamapps" {
			p = filepath.Dir(p)
		}
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, vf := range []string{
		filepath.Join(steamappsDir, "libraryfolders.vdf"),
		filepath.Join(filepath.Dir(steamappsDir), "config", "libraryfolders.vdf"),
	} {
		data, err := os.ReadFile(vf)
		if err != nil {
			continue
		}
		for _, m := range vdfPairRe.FindAllStringSubmatch(string(data), -1) {
			collect(m[2])
		}
	}
	return out
}

// looksLikePath filters out vdf noise like "name" "Deathwing".
func looksLikePath(p string) bool {
	if strings.ContainsRune(p, os.PathSeparator) || strings.ContainsAny(p, `/\`) {
		return true
	}
	// Windows drive letters, e.g. D:
	return len(p) >= 2 && p[1] == ':' && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}

// defaultSteamAppsDirs covers the common prefixes so a mod downloaded by the
// game itself is still found when the steamcmd setting points elsewhere.
func defaultSteamAppsDirs() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{
			`C:\Program Files (x86)\Steam\steamapps`,
			`C:\Program Files\Steam\steamapps`,
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		if home == "" {
			return nil
		}
		return []string{filepath.Join(home, "Library", "Application Support", "Steam", "steamapps")}
	default:
		home, _ := os.UserHomeDir()
		if home == "" {
			return nil
		}
		return []string{
			// SteamCMD's own root on Linux: +app_update 343050 and workshop
			// downloads land here even when steamcmd.sh lives elsewhere.
			filepath.Join(home, "Steam", "steamapps"),
			filepath.Join(home, ".steam", "steam", "steamapps"),
			filepath.Join(home, ".local", "share", "Steam", "steamapps"),
			"/usr/local/Steam/steamapps",
		}
	}
}

// ModDir returns the directory holding the mod, or "" when it is missing.
// A workshop download is only counted when modinfo.lua (or any content) is
// present, so a half-created folder is not reported as ready.
func ModDir(installRoot, steamCmdDir, id string) string {
	for _, dir := range ModCandidates(installRoot, steamCmdDir, id) {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "modinfo.lua")); err == nil {
			return dir
		}
		if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
			return dir
		}
	}
	return ""
}

// ModDownloaded reports whether the mod files exist somewhere the server loads.
func ModDownloaded(installRoot, steamCmdDir, id string) bool {
	return ModDir(installRoot, steamCmdDir, id) != ""
}
