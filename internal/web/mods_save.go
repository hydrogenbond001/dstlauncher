package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/store"
)

// modsSyncPayload is what POST /api/dst/{id}/mods/sync returns: the refreshed
// mods view plus exactly what the sync wrote.
type modsSyncPayload struct {
	Mods           modsPayload         `json:"mods"`
	Found          int                 `json:"found"`
	AddedSetup     []string            `json:"addedSetup"`
	AddedOverrides map[string][]string `json:"addedOverrides"`
	Warnings       []string            `json:"warnings,omitempty"`
}

// syncSaveMods makes the server's mod configuration match the 存档:
//
//   - mods the world save recorded (modindex) are enabled in that shard's
//     modoverrides.lua when the shard does not list them yet;
//   - every mod the cluster references goes into the download list
//     (dedicated_server_mods_setup.lua) so steamcmd fetches it on next update.
//
// Existing entries are never flipped: a mod the user disabled on purpose stays
// disabled and only gets downloaded. Both sets of writes go through
// dstpkg.WriteFileBackup, so every touched file keeps a .bak-<time> copy.
func (s *Server) syncSaveMods(p store.DSTProfile) (modsSyncPayload, error) {
	scan := dstpkg.ScanClusterMods(p.ClusterDir)
	res := modsSyncPayload{
		Found:          len(scan.IDs),
		AddedSetup:     []string{},
		AddedOverrides: map[string][]string{},
		Warnings:       append([]string(nil), scan.Warnings...),
	}

	shards, err := dstpkg.DetectShards(p.ClusterDir)
	if err != nil {
		return res, err
	}
	writes := []pendingWrite{}
	for _, sh := range shards {
		have := scan.Overrides[sh.Name]
		var missing []string
		for _, id := range scan.SaveIndex[sh.Name] {
			if _, ok := have[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) == 0 {
			continue
		}
		path := filepath.Join(sh.Dir, dstpkg.ModOverridesFile)
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", sh.Name, err))
			continue
		}
		out := data
		ok := true
		for _, id := range missing {
			next, err := dstpkg.EnsureMod(out, id, true)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", sh.Name, err))
				ok = false
				break
			}
			out = next
		}
		if !ok {
			continue
		}
		writes = append(writes, pendingWrite{path: path, data: out})
		res.AddedOverrides[sh.Name] = missing
	}
	if err := applyWrites(writes); err != nil {
		return res, err
	}

	if len(scan.IDs) > 0 {
		s.addSaveModsToSetup(p, scan.IDs, &res)
	}
	res.Mods = s.buildMods(p)
	return res, nil
}

// addSaveModsToSetup appends the ids missing from the download list. A missing
// server install is only a warning: the shard files were already updated and
// the next run can fill the list in.
func (s *Server) addSaveModsToSetup(p store.DSTProfile, ids []string, res *modsSyncPayload) {
	root, _, err := dstpkg.FindServer(s.paths.Settings.SteamCmdDir)
	if err != nil {
		res.Warnings = append(res.Warnings, "下载列表未写入: "+err.Error())
		return
	}
	path := filepath.Join(root, "mods", dstpkg.ModSetupFile)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", dstpkg.ModSetupFile, err))
		return
	}
	inSetup := dstpkg.SetupIDs(data)
	out := data
	for _, id := range ids {
		if inSetup[id] {
			continue
		}
		name := dstpkg.ModNameAt(root, s.paths.Settings.SteamCmdDir, id)
		out = dstpkg.AddSetup(out, id, name)
		inSetup[id] = true
		res.AddedSetup = append(res.AddedSetup, id)
	}
	if len(res.AddedSetup) == 0 {
		return
	}
	if err := dstpkg.WriteFileBackup(path, out); err != nil {
		res.AddedSetup = nil
		res.Warnings = append(res.Warnings, err.Error())
	}
}

// handleModsSyncSave is the manual "从存档同步 Mod" button; startDST and
// handleDSTCreate run the same sync on their own.
func (s *Server) handleModsSyncSave(w http.ResponseWriter, r *http.Request) {
	p, err := s.dstInstance(r)
	if err != nil {
		fail(w, http.StatusNotFound, "%v", err)
		return
	}
	res, err := s.syncSaveMods(p)
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// syncSaveModsAuto runs the sync before the launcher reads the mod files and
// leaves a trace in the instance log so the Logs tab explains the change.
func (s *Server) syncSaveModsAuto(p store.DSTProfile) {
	res, err := s.syncSaveMods(p)
	if err != nil {
		s.noteDstLog(p.ID, "从存档同步 Mod 失败: %v", err)
		return
	}
	if len(res.AddedSetup) == 0 && len(res.AddedOverrides) == 0 {
		return
	}
	s.noteDstLog(p.ID, "已从存档同步 Mod：下载列表 +%d，%s；重启后生效", len(res.AddedSetup), overridesSummary(res.AddedOverrides))
}

func overridesSummary(added map[string][]string) string {
	if len(added) == 0 {
		return "分片 modoverrides 无变化"
	}
	out := ""
	for _, shard := range []string{"Master", "Caves"} {
		if ids, ok := added[shard]; ok && len(ids) > 0 {
			if out != "" {
				out += "，"
			}
			out += fmt.Sprintf("%s +%d", shard, len(ids))
		}
	}
	if out == "" {
		return "分片 modoverrides 无变化"
	}
	return out
}

// noteDstLog appends a panel line to the instance's launcher log.
func (s *Server) noteDstLog(id, format string, args ...any) {
	path := filepath.Join(s.paths.Logs, "dst-"+id+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[panel] %s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
}
