package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"frpconsole/internal/app"
	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/store"
)

// newTestServer wires a real Server against temp dirs so routes and file
// writes are exercised end to end.
func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	// The panel also searches the user's own Steam dirs (~/Steam, ~/.steam) for
	// the server and workshop mods, so point HOME at the test root to keep a
	// real install on the developer's machine out of the results.
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	paths, err := app.Init(root)
	if err != nil {
		t.Fatal(err)
	}
	profs := store.New(filepath.Join(root, "profiles"))
	if err := profs.Load(); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dstStore := store.NewDST(dstDir)
	if err := dstStore.Load(); err != nil {
		t.Fatal(err)
	}
	assets := fstest.MapFS{"web/index.html": &fstest.MapFile{Data: []byte("x")}}
	s := New(paths, profs, dstStore, assets, "test")
	return s, root
}

func makeCluster(t *testing.T, root string) string {
	t.Helper()
	cluster := filepath.Join(root, "clusters", "onslaught")
	for _, sh := range []struct{ name, master, port string }{{"Master", "true", "10888"}, {"Caves", "false", "10889"}} {
		dir := filepath.Join(cluster, sh.name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		ini := "[SHARD]\nis_master = " + sh.master + "\n[NETWORK]\nserver_port = " + sh.port + "\n"
		if err := os.WriteFile(filepath.Join(dir, "server.ini"), []byte(ini), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cluster, "cluster.ini"), []byte("[GAMEPLAY]\ngame_mode = endless\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return cluster
}

func TestModsBatchEnablesManyIdsInOneWrite(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	p := store.DSTProfile{ID: "onslaught", Name: "onslaught", ClusterDir: cluster}
	if err := s.dstStore.Add(p); err != nil {
		t.Fatal(err)
	}

	body := `{"ids":["378160973","666123","https://steamcommunity.com/sharedfiles/filedetails/?id=999000123"],"enabled":true,"shards":["Master","Caves"]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/dst/onslaught/mods", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}

	for _, shard := range []string{"Master", "Caves"} {
		data, err := os.ReadFile(filepath.Join(cluster, shard, "modoverrides.lua"))
		if err != nil {
			t.Fatalf("%s: %v", shard, err)
		}
		text := string(data)
		for _, id := range []string{"378160973", "666123", "999000123"} {
			if !strings.Contains(text, `["workshop-`+id+`"] = { enabled = true }`) {
				t.Fatalf("%s missing id %s:\n%s", shard, id, text)
			}
		}
		entries, _, _, err := dstpkg.ParseModOverrides(data)
		if err != nil {
			t.Fatalf("%s output is not valid lua: %v", shard, err)
		}
		if len(entries) != 3 {
			t.Fatalf("%s entries = %d, want 3", shard, len(entries))
		}
	}
}

func TestModsBatchRejectsEmptySelection(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "c1", Name: "c1", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/api/dst/c1/mods", strings.NewReader(`{"ids":[],"enabled":true,"shards":["Master"]}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestModsBatchPayloadShape(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "c2", Name: "c2", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/api/dst/c2/mods", strings.NewReader(`{"ids":["111"],"enabled":false,"shards":["Master"]}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var payload modsPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Shards) != 2 {
		t.Fatalf("shards = %v", payload.Shards)
	}
	if len(payload.Mods) != 1 || payload.Mods[0].ID != "111" || payload.Mods[0].MasterEnabled {
		t.Fatalf("mods = %+v", payload.Mods)
	}
}
