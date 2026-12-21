package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"frpconsole/internal/frpx"
	"frpconsole/internal/store"
)

// fakeFRP puts a stand-in frpc/frps into data/bin so the import path can run
// without the real binary: it accepts everything except a config containing the
// word BAD, which it rejects the way frp's own verify would.
func fakeFRP(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake verify script uses sh")
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"verify\" ]; then\n" +
		"  if grep -q BAD \"$3\"; then echo \"config BAD: $3\" >&2; exit 1; fi\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	for _, name := range []string{"frpc", "frps"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// jsonQuote escapes s so it can sit inside a JSON string literal.
func jsonQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func TestImportProfileAddsDashboardWhenMissing(t *testing.T) {
	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)

	content := "serverAddr = \"1.2.3.4\"\nserverPort = 7000\n\n[[proxies]]\nname = \"ssh\"\ntype = \"tcp\"\nlocalPort = 22\nremotePort = 60022\n"
	body := `{"kind":"client","name":"tunnel-import","fillWebServer":true,"content":"` + jsonQuote(content) + `"}`
	rec := doJSON(t, s, http.MethodPost, "/api/profiles/import", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Name != "tunnel-import" || out.Kind != "client" {
		t.Fatalf("view = %+v", out.profileView)
	}
	if out.WebPort < 7400 || out.WebURL == "" {
		t.Fatalf("dashboard not filled in: %+v", out.profileView)
	}
	if len(out.Warnings) == 0 || !strings.Contains(out.Warnings[0], "已补充") {
		t.Fatalf("warnings = %v", out.Warnings)
	}

	cfg, err := os.ReadFile(filepath.Join(s.store.Dir(out.ID), "frpc.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(cfg)
	if !strings.Contains(text, "serverAddr") || !strings.Contains(text, "[[proxies]]") {
		t.Fatalf("original content must survive:\n%s", text)
	}
	if !strings.Contains(text, "store.path") {
		t.Fatalf("frpc needs store.path for dashboard proxy edits:\n%s", text)
	}
	port, user, pass := frpx.WebAuth(cfg)
	if port != out.WebPort || user != "admin" || pass == "" {
		t.Fatalf("WebAuth = %d/%q/%q", port, user, pass)
	}
	if _, ok := s.store.Get(out.ID); !ok {
		t.Fatal("profile not registered")
	}
}

func TestImportRejectsMismatchedKindAndBadConfig(t *testing.T) {
	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)

	// An frps file selected as frpc must fail with an actionable message.
	rec := doJSON(t, s, http.MethodPost, "/api/profiles/import",
		`{"kind":"client","name":"wrong","content":"bindPort = 7000\n"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "frps") {
		t.Fatalf("body = %s, want it to name frps", rec.Body.String())
	}
	if len(s.store.List()) != 0 {
		t.Fatalf("no profile may be created: %+v", s.store.List())
	}

	// frp's own verify decides; the profile directory must be rolled back.
	rec = doJSON(t, s, http.MethodPost, "/api/profiles/import",
		`{"kind":"server","name":"broken","content":"bindPort = 7000\n# BAD\n"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("verify failure not surfaced: %d %s", rec.Code, rec.Body.String())
	}
	if len(s.store.List()) != 0 {
		t.Fatal("profile registered after verify failure")
	}
	entries, err := os.ReadDir(s.paths.Profiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("profile dir left behind: %v", entries)
	}

	for _, bad := range []struct{ label, body string }{
		{"empty content", `{"kind":"client","name":"x","content":"  "}`},
		{"bad kind", `{"kind":"proxy","name":"x","content":"serverAddr = \"a\"\n"}`},
		{"unknown field", `{"kind":"client","name":"x","content":"a\n","oops":1}`},
	} {
		rec := doJSON(t, s, http.MethodPost, "/api/profiles/import", bad.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code %d body %s", bad.label, rec.Code, rec.Body.String())
		}
	}
}

func TestImportWithoutFillLeavesConfigUntouched(t *testing.T) {
	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)

	rec := doJSON(t, s, http.MethodPost, "/api/profiles/import",
		`{"kind":"client","fileName":"/home/me/frpc-dst.toml","fillWebServer":false,"content":"serverAddr = \"1.2.3.4\"\n"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Name != "frpc-dst" {
		t.Fatalf("name = %q, want the file's base name", out.Name)
	}
	if out.WebPort != 0 {
		t.Fatalf("WebPort = %d, want untouched config", out.WebPort)
	}
	if len(out.Warnings) == 0 || !strings.Contains(out.Warnings[0], "webServer") {
		t.Fatalf("warnings = %v", out.Warnings)
	}
	cfg, err := os.ReadFile(filepath.Join(s.store.Dir(out.ID), "frpc.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfg), "webServer") {
		t.Fatalf("config was modified:\n%s", cfg)
	}
}

func TestImportWarnsWhenDashboardAddressMissing(t *testing.T) {
	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)

	content := "bindPort = 7000\nwebServer.port = 7500\n"
	rec := doJSON(t, s, http.MethodPost, "/api/profiles/import",
		`{"kind":"server","name":"no-addr","fillWebServer":true,"content":"`+jsonQuote(content)+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.WebPort != 7500 {
		t.Fatalf("WebPort = %d, want the file's own port kept", out.WebPort)
	}
	found := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "所有网卡") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a missing-addr warning, got %v", out.Warnings)
	}
}

func TestImportNameFallbackAndDistinctPorts(t *testing.T) {
	taken := []store.Profile{{Name: "导入 frpc 1"}}
	if got := importName("", "client", taken); got != "导入 frpc 2" {
		t.Fatalf("importName = %q", got)
	}
	if got := importName("C:\\tmp\\frps-main.toml", "server", nil); got != "frps-main" {
		t.Fatalf("importName = %q", got)
	}

	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)
	ports := map[int]bool{}
	for _, name := range []string{"one", "two"} {
		body := `{"kind":"client","name":"` + name + `","fillWebServer":true,"content":"serverAddr = \"1.2.3.4\"\n"}`
		rec := doJSON(t, s, http.MethodPost, "/api/profiles/import", body)
		var out importResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.WebPort == 0 || ports[out.WebPort] {
			t.Fatalf("%s got port %d, already taken %v", name, out.WebPort, ports)
		}
		ports[out.WebPort] = true
	}
}

func TestImportKeepsExistingWebServerAndWarnsOnPublicBind(t *testing.T) {
	s, _ := newTestServer(t)
	fakeFRP(t, s.paths.Bin)

	content := "bindPort = 7000\nwebServer.addr = \"0.0.0.0\"\nwebServer.port = 7500\n"
	rec := doJSON(t, s, http.MethodPost, "/api/profiles/import",
		`{"kind":"server","name":"public-frps","fillWebServer":true,"content":"`+jsonQuote(content)+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.WebPort != 7500 {
		t.Fatalf("WebPort = %d, want the file's own 7500", out.WebPort)
	}
	found := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "不是回环地址") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a public-bind warning, got %v", out.Warnings)
	}
	cfg, err := os.ReadFile(filepath.Join(s.store.Dir(out.ID), "frps.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(cfg), "webServer.port") != 1 {
		t.Fatalf("must not append a second dashboard block:\n%s", cfg)
	}
}
