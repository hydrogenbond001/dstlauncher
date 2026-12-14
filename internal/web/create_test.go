package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"frpconsole/internal/store"
)

func TestFreeClusterDirBumpsWhenTaken(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Cluster_2"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := freeClusterDir(root, "Cluster_2")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "Cluster_3" {
		t.Fatalf("got %s, want Cluster_3", got)
	}
	// A free name is left untouched.
	got, err = freeClusterDir(root, "Cluster_9")
	if err != nil || filepath.Base(got) != "Cluster_9" {
		t.Fatalf("got %s err %v", got, err)
	}
}

func TestFreeClusterDirBumpsWithoutNumber(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mycluster"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := freeClusterDir(root, "mycluster")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "mycluster2" {
		t.Fatalf("got %s", got)
	}
}

func TestNextDisplayName(t *testing.T) {
	if got := nextDisplayName(nil); got != "服务器1" {
		t.Fatalf("empty list = %q", got)
	}
	if got := nextDisplayName([]string{"服务器1", "服务器2", "别的"}); got != "服务器3" {
		t.Fatalf("got %q, want 服务器3", got)
	}
}

func TestCreateClusterAllowsDuplicatePorts(t *testing.T) {
	root := t.TempDir()
	dir, err := createCluster(clusterSpec{
		DisplayName: "服务器1",
		Root:        root,
		ClusterName: "Cluster_2",
		MasterPort:  10999,
		CavesPort:   10999, // same as Master on purpose
		ShardPort:   10999, // same again
		EnableCaves: true,
	})
	if err != nil {
		t.Fatalf("duplicate ports must not block creation: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "cluster.ini"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "master_port = 10999") {
		t.Fatalf("cluster.ini = \n%s", data)
	}
}

func TestCreateClusterRejectsBadPort(t *testing.T) {
	_, err := createCluster(clusterSpec{
		DisplayName: "x", Root: t.TempDir(), ClusterName: "Cluster_2",
		MasterPort: 70000, ShardPort: 10888,
	})
	if err == nil || !strings.Contains(err.Error(), "端口无效") {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateClusterDefaultsClusterName(t *testing.T) {
	root := t.TempDir()
	dir, err := createCluster(clusterSpec{DisplayName: "n", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dir) != "Cluster_2" {
		t.Fatalf("dir = %s", dir)
	}
}

func TestDSTCreateUsesDefaults(t *testing.T) {
	s, root := newTestServer(t)
	rec := doJSON(t, s, http.MethodPost, "/api/dst", `{"mode":"new"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var v dstView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Name != "服务器1" {
		t.Fatalf("name = %q, want 服务器1", v.Name)
	}
	want := filepath.Join(root, "DoNotStarveTogether", "Cluster_2")
	if filepath.Clean(v.ClusterDir) != filepath.Clean(want) {
		t.Fatalf("clusterDir = %q, want %q", v.ClusterDir, want)
	}
	if _, err := os.Stat(filepath.Join(v.ClusterDir, "cluster.ini")); err != nil {
		t.Fatalf("cluster.ini missing: %v", err)
	}

	// A second blank submit must advance both the label and the folder.
	rec = doJSON(t, s, http.MethodPost, "/api/dst", `{"mode":"new"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("second create code %d body %s", rec.Code, rec.Body.String())
	}
	var v2 dstView
	if err := json.Unmarshal(rec.Body.Bytes(), &v2); err != nil {
		t.Fatal(err)
	}
	if v2.Name != "服务器2" {
		t.Fatalf("second name = %q", v2.Name)
	}
	if filepath.Base(v2.ClusterDir) != "Cluster_3" {
		t.Fatalf("second dir = %q", v2.ClusterDir)
	}
}

func TestDSTPortsEndpointListsClusterPorts(t *testing.T) {
	s, root := newTestServer(t)
	cluster := makeCluster(t, root)
	if err := os.WriteFile(filepath.Join(cluster, "cluster.ini"),
		[]byte("[GAMEPLAY]\ngame_mode = endless\n[SHARD]\nmaster_port = 10999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.dstStore.Add(store.DSTProfile{ID: "pa", Name: "服务器1", ClusterDir: cluster}); err != nil {
		t.Fatal(err)
	}
	rec := doJSON(t, s, http.MethodGet, "/api/dst/ports", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Ports []struct {
			Port int    `json:"port"`
			Who  string `json:"who"`
			What string `json:"what"`
		} `json:"ports"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[int]string{}
	for _, u := range out.Ports {
		got[u.Port] = u.Who + "/" + u.What
	}
	for _, port := range []int{10888, 10889, 10999} {
		if _, ok := got[port]; !ok {
			t.Fatalf("port %d missing in %v", port, got)
		}
	}
}
