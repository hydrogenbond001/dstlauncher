// Game config editor and in-game console (stdin/tail, reused from DST).
package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"frpconsole/internal/games/minecraft"
	"frpconsole/internal/games/terraria"
	"frpconsole/internal/store"
)

func (s *Server) handleGameConfigGet(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	cfg, err := gameConfigRead(kind, prof.GameDir)
	if err != nil {
		fail(w, http.StatusInternalServerError, "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGameConfigPut(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<17)).Decode(&raw); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: %v", err)
		return
	}
	if err := gameConfigWrite(kind, prof.GameDir, raw); err != nil {
		fail(w, http.StatusInternalServerError, "%v", err)
		return
	}
	s.handleGameConfigGet(w, r)
}

func gameConfigRead(kind, gameDir string) (map[string]any, error) {
	switch kind {
	case "minecraft":
		return minecraft.Backend.ConfigView(gameDir)
	case "terraria":
		return terraria.Backend.ConfigView(gameDir)
	}
	return nil, nil
}

func gameConfigWrite(kind, gameDir string, raw map[string]any) error {
	switch kind {
	case "minecraft":
		return minecraft.Backend.ConfigSave(gameDir, raw)
	case "terraria":
		return terraria.Backend.ConfigSave(gameDir, raw)
	}
	return nil
}

// ---- console ---- //

func (s *Server) handleGameConsoleSend(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	_, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	proc := s.gameProcFor(kind, id)
	if proc == nil || !proc.Running() {
		fail(w, http.StatusBadRequest, "%s %s 未在运行", kind, id)
		return
	}
	var req struct {
		Command string `json:"command"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: %v", err)
		return
	}
	cmd, err := cleanConsoleCommand(req.Command)
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := proc.WriteStdin(cmd + "\n"); err != nil {
		fail(w, http.StatusBadRequest, "指令发送失败: %v", err)
		return
	}
	_, seq := proc.Tail(0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": cmd, "seq": seq})
}

func (s *Server) handleGameConsoleTail(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	_, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	since := uint64(0)
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err == nil {
			since = n
		}
	}
	proc := s.gameProcFor(kind, id)
	if proc == nil || !proc.Running() {
		writeJSON(w, http.StatusOK, map[string]any{"running": false, "lines": []string{}, "next": since, "message": "未在运行"})
		return
	}
	lines, next := proc.Tail(since)
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, strings.TrimRight(ansiRE.ReplaceAllString(line, ""), "\r"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"running": true, "lines": out, "next": next})
}

// ---- autostart ---- //

func (s *Server) handleGameAutoStart(w http.ResponseWriter, r *http.Request) {
	_, id := r.PathValue("kind"), r.PathValue("id")
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: %v", err)
		return
	}
	if err := s.gameStore.SetAutoStart(id, req.Enabled); err != nil {
		fail(w, http.StatusInternalServerError, "%v", err)
		return
	}
	p, _ := s.gameStore.Get(id)
	writeJSON(w, http.StatusOK, s.gameView(p))
}

// ---- general: answers /api/state?game=mc|terraria / return list ---- //
// Already covered by handleGameList. Nothing else needed.
// The panel state endpoint adds a "games"/"gameList" key later.

// avoid unused import
var _ = store.GameProfile{}
