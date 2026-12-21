// frp-console can adopt configs the user already wrote. This file turns a pasted
// or picked TOML into a managed profile: sanity-check the kind, optionally add
// the missing dashboard block, then let frp's own `verify` have the final word.
package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"frpconsole/internal/app"
	"frpconsole/internal/frpx"
	"frpconsole/internal/store"
)

type importRequest struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	FileName string `json:"fileName"`
	Content  string `json:"content"`
	// FillWebServer adds webServer.* when the file has none, otherwise the
	// instance would have no dashboard link and no status API to poll.
	FillWebServer bool `json:"fillWebServer"`
}

type importResponse struct {
	profileView
	Warnings []string `json:"warnings,omitempty"`
}

const maxImportSize = 512 << 10

func (s *Server) handleProfileImport(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: %v", err)
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind != "client" && kind != "server" {
		fail(w, http.StatusBadRequest, "kind must be client or server")
		return
	}
	content := strings.ReplaceAll(req.Content, "\r\n", "\n")
	if strings.TrimSpace(content) == "" {
		fail(w, http.StatusBadRequest, "TOML 内容为空")
		return
	}
	if len(content) > maxImportSize {
		fail(w, http.StatusBadRequest, "TOML 过大（上限 %d KB）", maxImportSize/1024)
		return
	}
	// frpc/frps configs are not interchangeable; catch the mix-up early.
	if guess := frpx.GuessKind([]byte(content)); guess != "" && guess != kind {
		fail(w, http.StatusBadRequest,
			"这份 TOML 看起来是 %s 配置（%s），请把类型切换成 %s 再导入",
			binName(guess), guessHint(guess), binName(guess))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = importName(req.FileName, kind, s.store.List())
	}

	bin, err := s.paths.FindBin(binName(kind))
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}

	cfg := []byte(content)
	var warnings []string
	port, _, _ := frpx.WebAuth(cfg)
	switch {
	case port == 0 && req.FillWebServer:
		port = s.freeWebPort(kind)
		pass := randomPass()
		cfg = frpx.WithWebServer(cfg, kind, port, "admin", pass)
		warnings = append(warnings, fmt.Sprintf(
			"原配置没有 webServer，已补充：端口 %d，用户 admin，密码 %s（可在配置页修改）", port, pass))
	case port == 0:
		warnings = append(warnings,
			"配置没有 webServer：面板无法打开 dashboard，也读不到代理与运行状态")
	}
	if port > 0 {
		switch addr := frpx.WebBind(cfg); {
		case addr == "":
			warnings = append(warnings,
				"配置没有 webServer.addr，frp 默认会监听所有网卡；建议在配置页写 127.0.0.1")
		case !isLoopbackHost(addr):
			warnings = append(warnings, fmt.Sprintf(
				"webServer.addr = %s 不是回环地址，dashboard 可能暴露到局域网", addr))
		}
	}

	id := s.store.UniqueID(name)
	dir := s.store.Dir(id)
	cfgPath := filepath.Join(dir, frpx.ConfigName(kind))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(w, http.StatusInternalServerError, "create profile dir: %v", err)
		return
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := app.WriteAtomic(cfgPath, cfg, 0o644); err != nil {
		cleanup()
		fail(w, http.StatusInternalServerError, "write config: %v", err)
		return
	}
	if err := frpx.Verify(bin, cfgPath); err != nil {
		cleanup()
		fail(w, http.StatusBadRequest, "%s 校验未通过: %v", filepath.Base(bin), err)
		return
	}

	p := store.Profile{ID: id, Name: name, Kind: kind, CreatedAt: time.Now()}
	if err := s.store.Add(p); err != nil {
		cleanup()
		fail(w, http.StatusInternalServerError, "save profile: %v", err)
		return
	}
	writeJSON(w, http.StatusOK, importResponse{profileView: s.view(p), Warnings: warnings})
}

func guessHint(kind string) string {
	if kind == "server" {
		return "有 bindPort"
	}
	return "有 serverAddr 或 [[proxies]]"
}

// importName falls back to the file's own name, then to a numbered label, so the
// name field may be left alone when importing a folder of configs.
func importName(fileName, kind string, existing []store.Profile) string {
	if base := fileBaseName(fileName); base != "" {
		return base
	}
	label := "frpc"
	if kind == "server" {
		label = "frps"
	}
	used := make(map[string]bool, len(existing))
	for _, p := range existing {
		used[strings.ToLower(p.Name)] = true
	}
	for i := 1; i <= 200; i++ {
		candidate := fmt.Sprintf("导入 %s %d", label, i)
		if !used[strings.ToLower(candidate)] {
			return candidate
		}
	}
	return fmt.Sprintf("导入-%d", time.Now().Unix())
}

// fileBaseName strips directories and the extension, accepting either path
// separator no matter which OS the panel runs on.
func fileBaseName(fileName string) string {
	name := strings.TrimSpace(fileName)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if dot := strings.LastIndex(name, "."); dot > 0 {
		name = name[:dot]
	}
	return strings.TrimSpace(name)
}

// freeWebPort picks an unused dashboard port near frp's own defaults, checking
// both the registered profiles and what the OS will let us bind right now.
func (s *Server) freeWebPort(kind string) int {
	taken := map[int]bool{}
	if _, port, err := net.SplitHostPort(s.paths.Settings.Listen); err == nil {
		if n, err := strconv.Atoi(port); err == nil {
			taken[n] = true
		}
	}
	for _, p := range s.store.List() {
		if v := s.view(p); v.WebPort > 0 {
			taken[v.WebPort] = true
		}
	}
	base := 7400
	if kind == "server" {
		base = 7500
	}
	for i := 0; i < 200; i++ {
		candidate := base + i
		if taken[candidate] {
			continue
		}
		addr := "127.0.0.1:" + strconv.Itoa(candidate)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			continue
		}
		_ = ln.Close()
		return candidate
	}
	return base
}

func randomPass() string {
	var b [9]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(strings.Trim(strings.TrimSpace(host), `"`))
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
