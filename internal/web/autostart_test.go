package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"frpconsole/internal/store"
)

func doJSON(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *strings.Reader
	if body == "" {
		r = strings.NewReader("")
	} else {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestSettingsRoundTrip(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doJSON(t, s, http.MethodPut, "/api/settings",
		`{"listen":"127.0.0.1:19999","steamcmdDir":"/srv/steamcmd","autoOpen":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT code %d body %s", rec.Code, rec.Body.String())
	}
	var p settingsPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Listen != "127.0.0.1:19999" || p.SteamCmdDir != "/srv/steamcmd" {
		t.Fatalf("payload = %+v", p)
	}
	rec = doJSON(t, s, http.MethodGet, "/api/settings", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "127.0.0.1:19999") {
		t.Fatalf("GET code %d body %s", rec.Code, rec.Body.String())
	}
}

func TestSettingsRejectsBadListen(t *testing.T) {
	s, _ := newTestServer(t)
	for _, bad := range []string{"nope", "127.0.0.1:abc", "127.0.0.1:99999", "1.2.3.4.5:80"} {
		rec := doJSON(t, s, http.MethodPut, "/api/settings", `{"listen":"`+bad+`"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("listen %q accepted (%d)", bad, rec.Code)
		}
	}
	if s.paths.Settings.Listen == "nope" {
		t.Fatal("invalid listen persisted")
	}
}

func TestProfileAutoStartPersists(t *testing.T) {
	s, root := newTestServer(t)
	if err := s.store.Add(store.Profile{ID: "tunnel", Name: "tunnel", Kind: "client"}); err != nil {
		t.Fatal(err)
	}
	rec := doJSON(t, s, http.MethodPut, "/api/profiles/tunnel/autostart", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var v profileView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if !v.AutoStart {
		t.Fatalf("view = %+v", v)
	}
	data, err := os.ReadFile(filepath.Join(root, "profiles", "tunnel", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"autoStart": true`) {
		t.Fatalf("meta.json not updated: %s", data)
	}

	rec = doJSON(t, s, http.MethodPut, "/api/profiles/tunnel/autostart", `{"enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle off code %d", rec.Code)
	}

	rec = doJSON(t, s, http.MethodPut, "/api/profiles/ghost/autostart", `{"enabled":true}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing profile code %d", rec.Code)
	}
}

func TestDSTAutoStartPersists(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "c3", Name: "c3", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	rec := doJSON(t, s, http.MethodPut, "/api/dst/c3/autostart", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var v dstView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if !v.AutoStart {
		t.Fatalf("dstView = %+v", v)
	}
	if !s.dstStore.List()[0].AutoStart {
		t.Fatal("store not updated")
	}
}

// Auto-start must report failures instead of panicking when the game is absent.
func TestAutoStartInstancesReportsFailures(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "c4", Name: "missing-game", ClusterDir: cluster, AutoStart: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Add(store.Profile{ID: "p1", Name: "idle", Kind: "client"}); err != nil {
		t.Fatal(err)
	}
	started, failed := s.AutoStartInstances()
	if len(started) != 0 {
		t.Fatalf("started = %v", started)
	}
	if len(failed) != 1 || !strings.Contains(failed[0], "missing-game") {
		t.Fatalf("failed = %v", failed)
	}
}
