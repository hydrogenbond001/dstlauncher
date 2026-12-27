package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/store"
)

func writeModFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeServerInstall creates the steamcmd tree FindServer looks for, so the
// download list can be exercised without a real DST install.
func fakeServerInstall(t *testing.T, root string) (steamDir, installRoot string) {
	t.Helper()
	steamDir = filepath.Join(root, "steamcmd")
	installRoot = filepath.Join(steamDir, "steamapps", "common", "Don't Starve Together Dedicated Server")
	exes := []string{
		"bin/dontstarve_dedicated_server_nullrenderer",
		"bin64/dontstarve_dedicated_server_nullrenderer",
		"bin64/dontstarve_dedicated_server_nullrenderer_x64.exe",
		"bin/dontstarve_dedicated_server_nullrenderer.exe",
	}
	for _, rel := range exes {
		writeModFile(t, filepath.Join(installRoot, filepath.FromSlash(rel)), "bin")
	}
	return steamDir, installRoot
}

func TestModsSyncAddsSaveModsToShardsAndDownloadList(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	steam, installRoot := fakeServerInstall(t, root)
	s.paths.Settings.SteamCmdDir = steam
	if err := s.dstStore.Add(store.DSTProfile{ID: "onslaught", Name: "onslaught", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}

	writeModFile(t, filepath.Join(cluster, "Master", dstpkg.ModOverridesFile), `return {
  ["workshop-378160973"] = { enabled = true, configuration_options = { language = "zh" } },
  ["workshop-666123"] = { enabled = false },
}
`)
	writeModFile(t, filepath.Join(cluster, "Master", "save", "session", "ABCD1234", "Master", "modindex"),
		"workshop-378160973\nworkshop-500001\n")
	writeModFile(t, filepath.Join(cluster, "Caves", "save", "session", "ABCD1234", "Caves", "modindex"),
		"workshop-500001\n")

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/dst/onslaught/mods/sync", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var res modsSyncPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Found != 3 {
		t.Fatalf("found = %d, want 3", res.Found)
	}
	if got := strings.Join(res.AddedSetup, ","); got != "378160973,500001,666123" {
		t.Fatalf("addedSetup = %s", got)
	}
	if got := strings.Join(res.AddedOverrides["Master"], ","); got != "500001" {
		t.Fatalf("addedOverrides[Master] = %s", got)
	}
	if got := strings.Join(res.AddedOverrides["Caves"], ","); got != "500001" {
		t.Fatalf("addedOverrides[Caves] = %s", got)
	}

	// Master keeps its config options, keeps 666123 disabled, gains 500001.
	masterData, err := os.ReadFile(filepath.Join(cluster, "Master", dstpkg.ModOverridesFile))
	if err != nil {
		t.Fatal(err)
	}
	masterEntries, _, _, err := dstpkg.ParseModOverrides(masterData)
	if err != nil {
		t.Fatalf("master modoverrides.lua is not valid lua: %v", err)
	}
	state := map[string]bool{}
	for _, e := range masterEntries {
		state[e.ID] = e.Enabled
	}
	if len(state) != 3 || !state["378160973"] || state["666123"] || !state["500001"] {
		t.Fatalf("master state = %v (%s)", state, masterData)
	}
	if !strings.Contains(string(masterData), `language = "zh"`) {
		t.Fatalf("configuration_options dropped:\n%s", masterData)
	}

	// Caves only gets what its own save recorded.
	cavesData, err := os.ReadFile(filepath.Join(cluster, "Caves", dstpkg.ModOverridesFile))
	if err != nil {
		t.Fatal(err)
	}
	cavesEntries, _, _, err := dstpkg.ParseModOverrides(cavesData)
	if err != nil {
		t.Fatal(err)
	}
	if len(cavesEntries) != 1 || cavesEntries[0].ID != "500001" || !cavesEntries[0].Enabled {
		t.Fatalf("caves entries = %+v", cavesEntries)
	}

	setupPath := filepath.Join(installRoot, "mods", dstpkg.ModSetupFile)
	setupData, err := os.ReadFile(setupPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"378160973", "500001", "666123"} {
		if !strings.Contains(string(setupData), `ServerModSetup("`+id+`")`) {
			t.Fatalf("download list missing %s:\n%s", id, setupData)
		}
	}

	// The refreshed view reports the new mod as enabled on both shards.
	var item *modItem
	for i := range res.Mods.Mods {
		if res.Mods.Mods[i].ID == "500001" {
			item = &res.Mods.Mods[i]
		}
	}
	if item == nil || !item.MasterEnabled || !item.CavesEnabled || !item.InSetup {
		t.Fatalf("mod 500001 in payload = %+v", item)
	}

	// Running it again must be a no-op.
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/dst/onslaught/mods/sync", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("second sync code %d body %s", rec.Code, rec.Body.String())
	}
	// A fresh struct: json.Unmarshal merges into an existing map.
	var again modsSyncPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if len(again.AddedSetup) != 0 || len(again.AddedOverrides) != 0 {
		t.Fatalf("second sync wrote again: setup=%v overrides=%v", again.AddedSetup, again.AddedOverrides)
	}
}

func TestModsSyncLeavesClusterWithoutModsAlone(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	steam, installRoot := fakeServerInstall(t, root)
	s.paths.Settings.SteamCmdDir = steam
	if err := s.dstStore.Add(store.DSTProfile{ID: "clean", Name: "clean", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/dst/clean/mods/sync", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	for _, shard := range []string{"Master", "Caves"} {
		if _, err := os.Stat(filepath.Join(cluster, shard, dstpkg.ModOverridesFile)); !os.IsNotExist(err) {
			t.Fatalf("%s/modoverrides.lua must not be created for a mod-less save: %v", shard, err)
		}
	}
	if _, err := os.Stat(filepath.Join(installRoot, "mods", dstpkg.ModSetupFile)); !os.IsNotExist(err) {
		t.Fatalf("download list must not be created for a mod-less save: %v", err)
	}
}

func TestModsSyncRunsWhenClusterIsRegistered(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	steam, installRoot := fakeServerInstall(t, root)
	s.paths.Settings.SteamCmdDir = steam
	writeModFile(t, filepath.Join(cluster, "Master", "save", "session", "S1", "Master", "modindex"),
		"workshop-700001\n")

	body := `{"mode":"existing","clusterDir":"` + strings.ReplaceAll(cluster, `\`, `\\`) + `","name":"imported"}`
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/dst", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("create code %d body %s", rec.Code, rec.Body.String())
	}

	setupData, err := os.ReadFile(filepath.Join(installRoot, "mods", dstpkg.ModSetupFile))
	if err != nil {
		t.Fatalf("download list not written on register: %v", err)
	}
	if !strings.Contains(string(setupData), `ServerModSetup("700001")`) {
		t.Fatalf("download list = %s", setupData)
	}
	masterData, err := os.ReadFile(filepath.Join(cluster, "Master", dstpkg.ModOverridesFile))
	if err != nil {
		t.Fatalf("master modoverrides.lua not written on register: %v", err)
	}
	entries, _, _, err := dstpkg.ParseModOverrides(masterData)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != "700001" || !entries[0].Enabled {
		t.Fatalf("master entries = %+v", entries)
	}
	// The panel leaves a trace in the instance log so the Logs tab explains it.
	profs := s.dstStore.List()
	if len(profs) != 1 {
		t.Fatalf("profiles = %+v", profs)
	}
	logData, err := os.ReadFile(filepath.Join(s.paths.Logs, "dst-"+profs[0].ID+".log"))
	if err != nil {
		t.Fatalf("no launcher log written: %v", err)
	}
	if !strings.Contains(string(logData), "已从存档同步 Mod") {
		t.Fatalf("log = %s, want a sync note", logData)
	}
}
