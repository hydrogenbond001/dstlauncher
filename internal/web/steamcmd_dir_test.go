package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A first-run panel must report <data>/steamcmd as both the current and the
// default SteamCMD directory, so the DST bar works without typing a path.
func TestSteamCmdDirDefaultsToDataFolder(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doJSON(t, s, http.MethodGet, "/api/settings", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET code %d body %s", rec.Code, rec.Body.String())
	}
	var p settingsPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.SteamCmdDefault != filepath.Join(s.paths.Data, "steamcmd") {
		t.Fatalf("defaultSteamcmdDir = %q", p.SteamCmdDefault)
	}
	if p.SteamCmdDir != p.SteamCmdDefault {
		t.Fatalf("steamcmdDir = %q, want the default %q", p.SteamCmdDir, p.SteamCmdDefault)
	}

	// Clearing the field falls back instead of storing an empty value.
	rec = doJSON(t, s, http.MethodPut, "/api/settings", `{"steamcmdDir":"  "}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.SteamCmdDir != p.SteamCmdDefault {
		t.Fatalf("after clear steamcmdDir = %q, want %q", p.SteamCmdDir, p.SteamCmdDefault)
	}

	// An explicit path wins.
	rec = doJSON(t, s, http.MethodPut, "/api/settings", `{"steamcmdDir":"/srv/steamcmd"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.SteamCmdDir != "/srv/steamcmd" {
		t.Fatalf("steamcmdDir = %q, want /srv/steamcmd", p.SteamCmdDir)
	}
}

// A blank install request must land in the default folder; the pre-seeded
// bootstrap file keeps the request off the network.
func TestSteamCmdInstallBlankDirUsesDefault(t *testing.T) {
	s, _ := newTestServer(t)
	name := "steamcmd.sh"
	if runtime.GOOS == "windows" {
		name = "steamcmd.exe"
	}
	if err := os.MkdirAll(s.paths.SteamCmd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.paths.SteamCmd, name), []byte("bootstrap"), 0o755); err != nil {
		t.Fatal(err)
	}

	rec := doJSON(t, s, http.MethodPost, "/api/steamcmd/install", `{"dir":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Already     bool   `json:"already"`
		SteamCmdDir string `json:"steamcmdDir"`
		UsedDefault bool   `json:"usedDefault"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Already || !out.UsedDefault || out.SteamCmdDir != s.paths.SteamCmd {
		t.Fatalf("payload = %+v, want default dir %q", out, s.paths.SteamCmd)
	}
	if s.paths.Settings.SteamCmdDir != s.paths.SteamCmd {
		t.Fatalf("stored dir = %q", s.paths.Settings.SteamCmdDir)
	}
}
