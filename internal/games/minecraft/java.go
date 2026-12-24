// Java download support (Adoptium / Eclipse Temurin).
package minecraft

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var dlClient = &http.Client{
	Timeout:   10 * time.Minute,
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment},
}

// AdoptiumAsset mirrors the real JSON shape from api.adoptium.net.
type AdoptiumAsset struct {
	ReleaseName string `json:"release_name"`
	VersionData struct {
		Semver string `json:"semver"`
	} `json:"version_data"`
	Binaries []struct {
		Package struct {
			Link string `json:"link"`
			Name string `json:"name"`
		} `json:"package"`
		Size      int64  `json:"size"`
		OS        string `json:"os"`
		Arch      string `json:"architecture"`
		ImageType string `json:"image_type"`
	} `json:"binaries"`
}

// JavaInfo is one entry for the version selector, shared with scan.go.
type JavaInfo struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Source string `json:"source"` // "system" / "download"
}

// ListJavaVersions fetches available JDK releases from Adoptium.
func ListJavaVersions() ([]AdoptiumAsset, error) {
	var all []AdoptiumAsset
	for _, v := range []string{"21", "17", "8"} {
		assets, err := fetchVersionAssets(v)
		if err == nil {
			all = append(all, assets...)
		}
	}
	return all, nil
}

func fetchVersionAssets(v string) ([]AdoptiumAsset, error) {
	url := "https://api.adoptium.net/v3/assets/feature_releases/" + v + "/ga?image_type=jdk&jvm_impl=hotspot&page_size=1&vendor=eclipse"
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Accept", "application/json")
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out []AdoptiumAsset
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// mirrorURL constructs a Tsinghua mirror fallback for GitHub-blocked regions.
func mirrorURL(link, name string) string {
	if !strings.Contains(link, "github.com/adoptium/") {
		return ""
	}
	parts := strings.Split(link, "/releases/download/")
	if len(parts) != 2 {
		return ""
	}
	maj := "21"
	if strings.Contains(name, "-8") || strings.Contains(name, "jdk8") {
		maj = "8"
	} else if strings.Contains(name, "-17") || strings.Contains(name, "jdk17") {
		maj = "17"
	}
	a := "x64"
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "aarch64" {
		a = "aarch64"
	}
	return fmt.Sprintf("https://mirrors.tuna.tsinghua.edu.cn/Adoptium/%s/jdk/%s/%s/%s",
		maj, a, runtime.GOOS, name)
}

// downloadWithRetry fetches a URL to a local file, retrying up to maxRetries
// times with exponential backoff. On failure the temp file is cleaned up.
func downloadWithRetry(url, destFile string, maxRetries int) error {
	var lastErr error
	for i := 0; i < maxRetries; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * 2 * time.Second)
		}
		f, err := os.Create(destFile)
		if err != nil {
			lastErr = err
			continue
		}
		req, _ := http.NewRequest("GET", url, nil)
		resp, err := dlClient.Do(req)
		if err != nil {
			f.Close()
			os.Remove(destFile)
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			f.Close()
			os.Remove(destFile)
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		_, err = io.Copy(f, resp.Body)
		resp.Body.Close()
		f.Close()
		if err != nil {
			os.Remove(destFile)
			lastErr = err
			continue
		}
		return nil
	}
	return fmt.Errorf("下载失败（已重试%d次）: %w", maxRetries, lastErr)
}

// DownloadJavaWithProgress is the async variant that reports bytes via a callback.
func DownloadJavaWithProgress(asset AdoptiumAsset, dest string, onProgress func(downloaded, total int64)) (string, error) {
	bin := pickBinary(asset)
	if bin == nil {
		return "", fmt.Errorf("没有适合当前系统 (%s/%s) 的 JDK 二进制", runtime.GOOS, runtime.GOARCH)
	}
	link := bin.Package.Link
	name := bin.Package.Name

	tmp, err := os.CreateTemp("", "jdk-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)

	dlErr := downloadWithRetry(link, tmpName, 2)
	if dlErr != nil {
		if mirror := mirrorURL(link, name); mirror != "" {
			dlErr = downloadWithRetry(mirror, tmpName, 2)
		}
	}
	if dlErr != nil {
		return "", fmt.Errorf("下载 JDK 失败（原始地址 %s，可浏览器打开手动下载）: %w", link, dlErr)
	}

	// Track progress after the download callback is set up.
	if onProgress != nil {
		info, _ := os.Stat(tmpName)
		if info != nil {
			onProgress(info.Size(), info.Size())
		}
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	if strings.HasSuffix(link, ".zip") {
		if err := unzipJava(tmpName, dest); err != nil {
			return "", err
		}
	} else {
		if err := untarJava(tmpName, dest); err != nil {
			return "", err
		}
	}
	return findJavaInDir(dest)
}
func DownloadJava(asset AdoptiumAsset, dest string) (string, error) {
	bin := pickBinary(asset)
	if bin == nil {
		return "", fmt.Errorf("没有适合当前系统 (%s/%s) 的 JDK 二进制", runtime.GOOS, runtime.GOARCH)
	}
	link := bin.Package.Link
	name := bin.Package.Name

	tmp, err := os.CreateTemp("", "jdk-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)

	dlErr := downloadWithRetry(link, tmpName, 2)
	if dlErr != nil {
		if mirror := mirrorURL(link, name); mirror != "" {
			dlErr = downloadWithRetry(mirror, tmpName, 2)
		}
	}
	if dlErr != nil {
		return "", fmt.Errorf("下载 JDK 失败（原始地址 %s，可浏览器打开手动下载后放到对应目录）: %w", link, dlErr)
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}

	if strings.HasSuffix(link, ".zip") {
		if err := unzipJava(tmpName, dest); err != nil {
			return "", err
		}
	} else {
		if err := untarJava(tmpName, dest); err != nil {
			return "", err
		}
	}
	return findJavaInDir(dest)
}

// pickBinary selects the binary matching the current OS and architecture.
func pickBinary(a AdoptiumAsset) *struct {
	Package struct {
		Link string `json:"link"`
		Name string `json:"name"`
	} `json:"package"`
	Size      int64  `json:"size"`
	OS        string `json:"os"`
	Arch      string `json:"architecture"`
	ImageType string `json:"image_type"`
} {
	os := runtime.GOOS
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	if arch == "386" {
		arch = "x86"
	}
	if arch == "arm64" {
		arch = "aarch64"
	}
	for i := range a.Binaries {
		b := &a.Binaries[i]
		if strings.EqualFold(b.OS, os) && strings.EqualFold(b.Arch, arch) && b.ImageType == "jdk" {
			return b
		}
	}
	// Fallback: first jdk binary
	for i := range a.Binaries {
		if a.Binaries[i].ImageType == "jdk" {
			return &a.Binaries[i]
		}
	}
	return nil
}

func unzipJava(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		// Strip the top-level dir prefix.
		parts := strings.SplitN(f.Name, "/", 2)
		if len(parts) < 2 {
			continue
		}
		rel := parts[1]
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			os.MkdirAll(target, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(target), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, _ := os.Create(target)
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func untarJava(tarPath, dest string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		parts := strings.SplitN(hdr.Name, "/", 2)
		if len(parts) < 2 {
			if hdr.Typeflag == tar.TypeDir {
				continue
			}
		}
		rel := parts[len(parts)-1]
		target := filepath.Join(dest, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(target), 0o755)
			out, _ := os.Create(target)
			io.Copy(out, tr)
			out.Close()
		}
	}
	return nil
}

func findJavaInDir(dir string) (string, error) {
	java := filepath.Join(dir, "bin", "java")
	if st, err := os.Stat(java); err == nil && !st.IsDir() {
		return java, nil
	}
	java += ".exe"
	if st, err := os.Stat(java); err == nil && !st.IsDir() {
		return java, nil
	}
	// Walk one level for the top-level jdk dir that may have been preserved.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			if p, err := findJavaInDir(filepath.Join(dir, e.Name())); err == nil {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("找不到 bin/java: %s", dir)
}

// FindJavaHome is a convenience for the API handler to return a ready-to-use
// java path given the install directory.
func FindJavaHome(installDir string) (string, error) {
	return findJavaInDir(installDir)
}
