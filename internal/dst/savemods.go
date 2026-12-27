package dst

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ClusterSaveMods is everything a cluster (存档) says about its mods:
//
//   - Overrides: per shard, the workshop mods listed in that shard's
//     modoverrides.lua together with their current enabled flag, so a mod the
//     user turned off is never switched back on by a sync.
//   - SaveIndex: per shard, the mods the world save itself recorded. DST writes
//     them into <shard>/save/session/<session>/<shard>/modindex while saving the
//     world, which is the only place a save lists its mods when the cluster came
//     from someone else's machine or the modoverrides.lua got replaced.
//   - IDs: every workshop id referenced anywhere in the cluster, sorted.
type ClusterSaveMods struct {
	Overrides map[string]map[string]bool
	SaveIndex map[string][]string
	IDs       []string
	Warnings  []string
}

const (
	// saveModIndexName is the file DST saves next to the world snapshot; dev
	// branches append a suffix ("modindex_<branch>"), so the prefix is matched.
	saveModIndexName = "modindex"
	// session/<sid>/<shardid>/modindex sits four levels below save/; a few
	// extra levels cover older layouts without walking the whole save tree.
	saveModScanDepth = 6
	// modindex is a short list of names; anything bigger is a world snapshot.
	saveModIndexMaxSize = 4 << 20
)

var saveModWorkshopRe = regexp.MustCompile(`workshop-([0-9]{5,})`)

// ScanClusterMods reads a cluster (存档) and reports which workshop mods it
// references. It never writes anything, so callers stay in control of the
// files they touch.
func ScanClusterMods(clusterDir string) ClusterSaveMods {
	out := ClusterSaveMods{
		Overrides: map[string]map[string]bool{},
		SaveIndex: map[string][]string{},
	}
	shards, err := DetectShards(clusterDir)
	if err != nil {
		out.Warnings = append(out.Warnings, "读取世界列表失败: "+err.Error())
		return out
	}
	seen := map[string]bool{}
	note := func(ids ...string) {
		for _, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out.IDs = append(out.IDs, id)
		}
	}
	for _, sh := range shards {
		entries := map[string]bool{}
		path := filepath.Join(sh.Dir, ModOverridesFile)
		data, err := os.ReadFile(path)
		switch {
		case err != nil && !os.IsNotExist(err):
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s/%s: %v", sh.Name, ModOverridesFile, err))
		case err == nil:
			list, _, _, perr := ParseModOverrides(data)
			if perr != nil {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s/%s: %v", sh.Name, ModOverridesFile, perr))
				break
			}
			for _, e := range list {
				entries[e.ID] = e.Enabled
				note(e.ID)
			}
		}
		out.Overrides[sh.Name] = entries
		if ids := scanSaveModIndex(filepath.Join(sh.Dir, "save")); len(ids) > 0 {
			out.SaveIndex[sh.Name] = ids
			note(ids...)
		}
	}
	sort.Strings(out.IDs)
	return out
}

// scanSaveModIndex collects the workshop ids recorded in one shard's save.
// Every other file in a save is a binary world snapshot, so only the small
// modindex files are opened.
func scanSaveModIndex(saveDir string) []string {
	info, err := os.Stat(saveDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	found := map[string]bool{}
	_ = filepath.WalkDir(saveDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			rel, rerr := filepath.Rel(saveDir, path)
			if rerr == nil && strings.Count(filepath.ToSlash(rel), "/") > saveModScanDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !isModIndexFile(d.Name()) {
			return nil
		}
		if fi, err := d.Info(); err != nil || fi.Size() > saveModIndexMaxSize {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, m := range saveModWorkshopRe.FindAllStringSubmatch(string(data), -1) {
			found[m[1]] = true
		}
		return nil
	})
	if len(found) == 0 {
		return nil
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func isModIndexFile(name string) bool {
	n := strings.ToLower(name)
	return n == saveModIndexName || strings.HasPrefix(n, saveModIndexName+"_")
}
