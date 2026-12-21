package web

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/store"
)

type consoleTail struct {
	Running bool     `json:"running"`
	Shard   string   `json:"shard"`
	Lines   []string `json:"lines"`
	Next    uint64   `json:"next"`
	Message string   `json:"message"`
}

func TestConsoleShardSelection(t *testing.T) {
	shards := []dstpkg.Shard{{Name: "Caves"}, {Name: "Master", IsMaster: true}}
	if sh, err := consoleShard(shards, ""); err != nil || sh.Name != "Master" {
		t.Fatalf("blank shard = %+v, %v; want the master", sh, err)
	}
	if sh, err := consoleShard(shards, " caves "); err != nil || sh.Name != "Caves" {
		t.Fatalf("named shard = %+v, %v", sh, err)
	}
	if _, err := consoleShard(shards, "Nether"); err == nil {
		t.Fatal("unknown shard accepted")
	}
	if _, err := consoleShard(nil, ""); err == nil {
		t.Fatal("cluster without worlds accepted")
	}
	// A single non-master shard is still usable.
	if sh, err := consoleShard([]dstpkg.Shard{{Name: "Caves"}}, ""); err != nil || sh.Name != "Caves" {
		t.Fatalf("only shard = %+v, %v", sh, err)
	}
}

func TestCleanConsoleCommand(t *testing.T) {
	for _, bad := range []string{"", "   ", "c_save()\nprint(1)", "c_save()\rx", "x " + strings.Repeat("y", consoleCommandMax)} {
		if _, err := cleanConsoleCommand(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	got, err := cleanConsoleCommand("  c_shutdown(true)  ")
	if err != nil || got != "c_shutdown(true)" {
		t.Fatalf("got %q, err %v", got, err)
	}
}

func TestConsoleRejectsWhenShardIsIdle(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "onslaught", Name: "onslaught", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}

	rec := doJSON(t, s, http.MethodPost, "/api/dst/onslaught/console", `{"shard":"Master","command":"c_save()"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "未在运行") {
		t.Fatalf("idle POST = %d %s", rec.Code, rec.Body.String())
	}
	// Bad input is caught before any process lookup.
	rec = doJSON(t, s, http.MethodPost, "/api/dst/onslaught/console", `{"shard":"Master","command":"a\nb"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "一条指令") {
		t.Fatalf("multi-line POST = %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, s, http.MethodPost, "/api/dst/nope/console", `{"command":"c_save()"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown instance = %d", rec.Code)
	}

	// Polling a stopped server is normal: report it instead of an error.
	rec = doJSON(t, s, http.MethodGet, "/api/dst/onslaught/console?shard=Master", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("idle GET = %d %s", rec.Code, rec.Body.String())
	}
	var idle consoleTail
	if err := json.Unmarshal(rec.Body.Bytes(), &idle); err != nil {
		t.Fatal(err)
	}
	if idle.Running || idle.Message == "" || len(idle.Lines) != 0 {
		t.Fatalf("idle GET payload = %+v", idle)
	}
}

// TestConsoleRoundTrip uses cat as a stand-in shard: whatever is written to its
// stdin comes back on stdout, exactly like the DST console does.
func TestConsoleRoundTrip(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := s.dstStore.Add(store.DSTProfile{ID: "cluster", Name: "cluster", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("cat not available")
	}
	proc := s.dstShardProc("cluster", "Master")
	if err := proc.Start(cat, nil, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = proc.Stop(time.Second) }()
	if !proc.Running() {
		t.Fatal("stand-in shard did not start")
	}

	rec := doJSON(t, s, http.MethodPost, "/api/dst/cluster/console", `{"command":"c_save()"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body.String())
	}
	var sent struct {
		OK      bool   `json:"ok"`
		Shard   string `json:"shard"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sent); err != nil {
		t.Fatal(err)
	}
	if !sent.OK || sent.Shard != "Master" || sent.Command != "c_save()" {
		t.Fatalf("payload = %+v", sent)
	}

	deadline := time.Now().Add(3 * time.Second)
	var tail consoleTail
	for {
		rec = doJSON(t, s, http.MethodGet, "/api/dst/cluster/console?since=0", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &tail); err != nil {
			t.Fatal(err)
		}
		if len(tail.Lines) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !tail.Running || tail.Shard != "Master" {
		t.Fatalf("tail = %+v", tail)
	}
	if len(tail.Lines) == 0 || tail.Lines[len(tail.Lines)-1] != "c_save()" {
		t.Fatalf("console output = %v, want the command echo", tail.Lines)
	}
	// The cursor is monotonic: nothing new after it.
	rec = doJSON(t, s, http.MethodGet, "/api/dst/cluster/console?since="+strconv.FormatUint(tail.Next, 10), "")
	var next consoleTail
	if err := json.Unmarshal(rec.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if len(next.Lines) != 0 {
		t.Fatalf("cursor replayed lines: %v", next.Lines)
	}
}
