package dst

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFindSteamCmdAndServer(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"steamcmd.sh", "steamcmd.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	game := filepath.Join(dir, "steamapps", "common", "Don't Starve Together Dedicated Server")
	rel := serverExeCandidates()[0]
	exe := filepath.Join(game, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd, err := FindSteamCmd(dir)
	if err != nil {
		t.Fatalf("FindSteamCmd: %v", err)
	}
	if filepath.Dir(cmd) != dir {
		t.Errorf("steamcmd = %q, want inside %q", cmd, dir)
	}

	root, path, err := FindServer(dir)
	if err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if root != game || path != exe {
		t.Errorf("FindServer = (%q, %q), want (%q, %q)", root, path, game, exe)
	}
}

func TestLaunchArgs(t *testing.T) {
	cluster := filepath.Join("data", "Klei", "DoNotStarveTogether", "Cluster_2")
	abs, err := filepath.Abs(cluster)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(abs))
	args := LaunchArgs(cluster, "Master")
	want := []string{
		"-persistent_storage_root", root,
		"-conf_dir", "DoNotStarveTogether",
		"-cluster", "Cluster_2",
		"-shard", "Master",
		"-console",
	}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("LaunchArgs = %v, want %v", args, want)
	}
}

func TestLaunchArgsAccountIDLayer(t *testing.T) {
	cluster := filepath.Join("data", "Klei", "DoNotStarveTogether", "1476217985", "Cluster_2")
	abs, err := filepath.Abs(cluster)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(abs)))
	args := LaunchArgs(cluster, "Caves")
	want := []string{
		"-persistent_storage_root", root,
		"-conf_dir", "DoNotStarveTogether",
		"-cluster", "Cluster_2",
		"-shard", "Caves",
		"-console",
	}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("LaunchArgs = %v, want %v", args, want)
	}
}

func TestWriteConfigPreservesUnknownKeysAndCRLF(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "Master"), 0o755); err != nil {
		t.Fatal(err)
	}
	cluster := strings.Join([]string{
		"[GAMEPLAY]",
		"game_mode = survival",
		"max_players = 6",
		"unknown_keep_me = yes",
		"",
		"[NETWORK]",
		"cluster_name = old",
		"cluster_cloud_id = 7ACD",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(dir, "cluster.ini"), []byte(cluster), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Master", "server.ini"),
		[]byte("[NETWORK]\r\nserver_port = 10999\r\n\r\n[SHARD]\r\nis_master = true\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	view, err := ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	view.Cluster.Name = "new name"
	view.Cluster.MaxPlayers = 8
	if err := WriteConfig(view); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "cluster.ini"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "unknown_keep_me = yes") {
		t.Errorf("unknown key was dropped:\n%s", text)
	}
	if !strings.Contains(text, "cluster_cloud_id = 7ACD") {
		t.Errorf("unknown network key was dropped:\n%s", text)
	}
	if !strings.Contains(text, "cluster_name = new name") || !strings.Contains(text, "max_players = 8") {
		t.Errorf("updates not written:\n%s", text)
	}
	if !strings.Contains(text, "\r\n") || strings.Count(text, "\n") != strings.Count(text, "\r\n") {
		t.Errorf("CRLF was not preserved:\n%q", text)
	}
}

func TestDetectShards(t *testing.T) {
	dir := t.TempDir()
	for name, master := range map[string]bool{"Master": true, "Caves": false} {
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		ini := "[NETWORK]\nserver_port = " + map[bool]string{true: "10999", false: "10998"}[master] +
			"\n\n[SHARD]\nis_master = " + map[bool]string{true: "true", false: "false"}[master] + "\n"
		if err := os.WriteFile(filepath.Join(sub, "server.ini"), []byte(ini), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shards, err := DetectShards(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(shards) != 2 || !shards[0].IsMaster || shards[0].Name != "Master" {
		t.Fatalf("unexpected shards: %+v", shards)
	}
}

// writeServerExe creates one install root holding the preferred server binary.
func writeServerExe(t *testing.T, root string) string {
	t.Helper()
	exe := filepath.Join(root, filepath.FromSlash(serverExeCandidates()[0]))
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// isolateHome keeps the per-user Steam dirs out of these tests: a real
// ~/Steam/steamapps install on the machine would otherwise answer the search.
func isolateHome(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("default Steam dirs are fixed paths on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// The reported bug: on Linux steamcmd.sh downloads into ~/Steam/steamapps even
// when it lives somewhere else, so a server installed that way was invisible and
// the panel kept saying 未找到服务器.
func TestFindServerUnderHomeSteam(t *testing.T) {
	home := isolateHome(t)
	game := filepath.Join(home, "Steam", "steamapps", "common", "Don't Starve Together Dedicated Server")
	exe := writeServerExe(t, game)
	steamcmdDir := filepath.Join(home, "panel", "data", "steamcmd")
	if err := os.MkdirAll(steamcmdDir, 0o755); err != nil {
		t.Fatal(err)
	}

	root, path, err := FindServer(steamcmdDir)
	if err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if root != game || path != exe {
		t.Fatalf("FindServer = (%q, %q), want (%q, %q)", root, path, game, exe)
	}
}

// steamcmd unpacked inside a Steam root (…/Steam/steamcmd) installs next to it.
func TestFindServerUnderParentSteamApps(t *testing.T) {
	home := isolateHome(t)
	steamRoot := filepath.Join(home, "Steam")
	steamcmdDir := filepath.Join(steamRoot, "steamcmd")
	if err := os.MkdirAll(steamcmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(steamRoot, "steamapps", "common", "Don't Starve Together Dedicated Server")
	exe := writeServerExe(t, game)

	root, path, err := FindServer(steamcmdDir)
	if err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if root != game || path != exe {
		t.Fatalf("FindServer = (%q, %q), want (%q, %q)", root, path, game, exe)
	}
}

// A second Steam library listed in libraryfolders.vdf can hold the server too.
func TestFindServerInSecondLibrary(t *testing.T) {
	isolateHome(t)
	base := t.TempDir()
	steamcmdDir := filepath.Join(base, "steamcmd")
	lib := filepath.Join(base, "lib2")
	game := filepath.Join(lib, "steamapps", "common", "Don't Starve Together Dedicated Server")
	exe := writeServerExe(t, game)

	if err := os.MkdirAll(filepath.Join(steamcmdDir, "steamapps", "common"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Forward-slash paths keep the vdf readable on both platforms.
	vdf := `"libraryfolders"` + "\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\"" + filepath.ToSlash(lib) + "\"\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(steamcmdDir, "steamapps", "libraryfolders.vdf"), []byte(vdf), 0o644); err != nil {
		t.Fatal(err)
	}

	root, path, err := FindServer(steamcmdDir)
	if err != nil {
		t.Fatalf("FindServer: %v", err)
	}
	if root != game || path != exe {
		t.Fatalf("FindServer = (%q, %q), want (%q, %q)", root, path, game, exe)
	}
}

func TestFindServerReportsSearchedDirs(t *testing.T) {
	isolateHome(t)
	steamcmdDir := t.TempDir()
	empty := filepath.Join(steamcmdDir, "steamapps", "common")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := FindServer(steamcmdDir)
	if err == nil {
		t.Fatal("expected an error for an empty install")
	}
	if !strings.Contains(err.Error(), "未找到服务器") || !strings.Contains(err.Error(), empty) {
		t.Fatalf("error should name the searched dir, got: %v", err)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
