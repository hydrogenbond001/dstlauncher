package dst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile is a tiny fixture helper: it creates parent dirs so a save tree can
// be spelled out in one line per file.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func saveCluster(t *testing.T) string {
	t.Helper()
	cluster := filepath.Join(t.TempDir(), "clusters", "MyDedicatedServer")
	writeFile(t, filepath.Join(cluster, "cluster.ini"), "[GAMEPLAY]\ngame_mode = survival\n")
	writeFile(t, filepath.Join(cluster, "Master", "server.ini"), "[SHARD]\nis_master = true\n[NETWORK]\nserver_port = 10888\n")
	writeFile(t, filepath.Join(cluster, "Caves", "server.ini"), "[SHARD]\nis_master = false\n[NETWORK]\nserver_port = 10889\n")
	return cluster
}

func TestScanClusterModsMergesOverridesAndSaveIndex(t *testing.T) {
	cluster := saveCluster(t)
	writeFile(t, filepath.Join(cluster, "Master", ModOverridesFile), `return {
  ["workshop-378160973"] = { enabled = true, configuration_options = { k = "v" } },
  ["workshop-666123"] = { enabled = false },
}
`)
	// The world save recorded two mods, one of which the shard config lost.
	session := filepath.Join("save", "session", "1A2B3C4D", "Master")
	writeFile(t, filepath.Join(cluster, "Master", session, "modindex"),
		"workshop-378160973\nworkshop-500001\n")
	// A dev-branch save names the file modindex_<branch>.
	writeFile(t, filepath.Join(cluster, "Caves", "save", "session", "9Z8Y", "Caves", "modindex_dev"),
		`{"mods":["workshop-500001","workshop-500002"]}`)
	// World snapshots and unrelated files must never be parsed as mod lists.
	writeFile(t, filepath.Join(cluster, "Master", session, "0000000001"),
		"workshop-999999 binary blob")
	writeFile(t, filepath.Join(cluster, "Master", "save", "index"), "workshop-888888\n")

	got := ScanClusterMods(cluster)
	if len(got.Warnings) != 0 {
		t.Fatalf("warnings = %v", got.Warnings)
	}
	if want := []string{"378160973", "500001", "500002", "666123"}; strings.Join(got.IDs, ",") != strings.Join(want, ",") {
		t.Fatalf("ids = %v, want %v", got.IDs, want)
	}
	if m := got.Overrides["Master"]; !m["378160973"] || m["666123"] || len(m) != 2 {
		t.Fatalf("master overrides = %v", m)
	}
	if len(got.Overrides["Caves"]) != 0 {
		t.Fatalf("caves overrides = %v, want empty", got.Overrides["Caves"])
	}
	if s := got.SaveIndex["Master"]; len(s) != 2 || s[0] != "378160973" || s[1] != "500001" {
		t.Fatalf("master save index = %v", s)
	}
	if s := got.SaveIndex["Caves"]; len(s) != 2 || s[0] != "500001" || s[1] != "500002" {
		t.Fatalf("caves save index = %v", s)
	}
}

func TestScanClusterModsReportsBrokenOverrides(t *testing.T) {
	cluster := saveCluster(t)
	writeFile(t, filepath.Join(cluster, "Master", ModOverridesFile), "return {\n  [\"workshop-1\"] = { enabled = true\n")
	got := ScanClusterMods(cluster)
	if len(got.Warnings) == 0 {
		t.Fatal("expected a warning for the truncated modoverrides.lua")
	}
	if !strings.Contains(got.Warnings[0], "Master") {
		t.Fatalf("warning = %q, want it to name the shard", got.Warnings[0])
	}
}

func TestScanClusterModsSurvivesMissingCluster(t *testing.T) {
	got := ScanClusterMods(filepath.Join(t.TempDir(), "nope"))
	if len(got.IDs) != 0 || len(got.Warnings) == 0 {
		t.Fatalf("ids = %v warnings = %v", got.IDs, got.Warnings)
	}
}
