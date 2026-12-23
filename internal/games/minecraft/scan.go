package minecraft

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// FindSystemJavas scans common install locations and returns a deduped list
// suitable for the version-select dropdown.
func FindSystemJavas(dataDir string) []JavaInfo {
	var out []JavaInfo
	seen := map[string]bool{}

	// 1. PATH
	if p, err := exec.LookPath("java"); err == nil {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, JavaInfo{Path: p, Label: "系统 (PATH)", Source: "system"})
		}
	}

	// 2. Common install roots
	roots := commonJavaRoots()
	for _, root := range roots {
		filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			name := filepath.Base(path)
			if !isJavaBin(name) {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			ver := javaVersionFromPath(path)
			label := fmt.Sprintf("%s (系统)", ver)
			out = append(out, JavaInfo{Path: path, Label: label, Source: "system"})
			return filepath.SkipDir // one java per install dir
		})
	}

	// 3. Panel-downloaded JDKs
	javaDir := filepath.Join(dataDir, "java")
	entries, _ := os.ReadDir(javaDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p, err := findJavaInDir(filepath.Join(javaDir, e.Name()))
		if err != nil || seen[p] {
			continue
		}
		seen[p] = true
		ver := e.Name()
		out = append(out, JavaInfo{Path: p, Label: ver + " (已下载)", Source: "download"})
	}

	return out
}

// JavaInfo is one entry for the version selector.
type JavaInfo struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Source string `json:"source"` // "system" / "download"
}

func commonJavaRoots() []string {
	var roots []string
	switch runtime.GOOS {
	case "linux":
		roots = []string{"/usr/lib/jvm", "/usr/local/lib/jvm", "/opt/java", "/usr/java"}
	case "windows":
		roots = []string{`C:\Program Files\Java`, `C:\Program Files\Eclipse Adoptium`, `C:\Program Files\Eclipse Foundation`}
	}
	var exist []string
	for _, r := range roots {
		if st, err := os.Stat(r); err == nil && st.IsDir() {
			exist = append(exist, r)
		}
	}
	return exist
}

func isJavaBin(name string) bool {
	n := strings.ToLower(name)
	return n == "java" || n == "java.exe"
}

func javaVersionFromPath(path string) string {
	// Walk up from bin/java to the JDK root.
	dir := filepath.Dir(filepath.Dir(path))
	// Try the release file (Java 9+):
	if data, err := os.ReadFile(filepath.Join(dir, "release")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "JAVA_VERSION=") {
				v := strings.Trim(strings.TrimPrefix(line, "JAVA_VERSION="), `"`)
				return "JDK " + v
			}
		}
	}
	// Older JRE has a 'version' file.
	if data, err := os.ReadFile(filepath.Join(dir, "version")); err == nil {
		v := strings.TrimSpace(string(data))
		if strings.Contains(v, "1.8") {
			return "JDK 8"
		}
	}
	// Fallback: directory name.
	return filepath.Base(dir)
}
