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
	"strings"
	"time"
)

var dlClient = &http.Client{Timeout: 5 * time.Minute}

// JavaAsset describes one downloadable JDK binary from the Adoptium API.
type JavaAsset struct {
	Version     string `json:"version"`
	ReleaseName string `json:"release_name"`
	Binary      struct {
		Package struct {
			Link string `json:"link"`
			Name string `json:"name"`
		} `json:"package"`
		Size int64 `json:"size"`
	} `json:"binary"`
}

// ListJavaVersions fetches the available JDK versions from Adoptium.
func ListJavaVersions() ([]JavaAsset, error) {
	req, _ := http.NewRequest("GET", "https://api.adoptium.net/v3/assets/feature_releases/17/ga?image_type=jdk&jvm_impl=hotspot&page_size=3", nil)
	req.Header.Set("Accept", "application/json")
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out []JavaAsset
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	// Also fetch 21 and 8
	for _, v := range []string{"21", "8"} {
		assets, err := fetchVersionAssets(v)
		if err == nil {
			out = append(out, assets...)
		}
	}
	return out, nil
}

func fetchVersionAssets(v string) ([]JavaAsset, error) {
	url := "https://api.adoptium.net/v3/assets/feature_releases/" + v + "/ga?image_type=jdk&jvm_impl=hotspot&page_size=1"
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Accept", "application/json")
	resp, err := dlClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out []JavaAsset
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// DownloadJava downloads a JDK from the Adoptium asset and extracts it to dest.
// dest should be an empty or non-existent directory.
func DownloadJava(asset JavaAsset, dest string) (string, error) {
	link := asset.Binary.Package.Link
	req, _ := http.NewRequest("GET", link, nil)
	resp, err := dlClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载 JDK: %w", err)
	}
	defer resp.Body.Close()

	tmp, err := os.CreateTemp("", "jdk-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("下载 JDK: %w", err)
	}
	tmp.Close()

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}

	// The Adoptium archive has a top-level directory like jdk-21+35.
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
