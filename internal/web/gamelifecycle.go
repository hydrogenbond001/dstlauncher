// Game lifecycle: start / stop / restart / logs / status.
package web

import (
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"frpconsole/internal/unit"
)

func (s *Server) gameProc(kind, id string) *unit.Proc {
	return s.proc(gameProcKey(kind, id), gameLogName(kind, id))
}

func (s *Server) gameProcFor(kind, id string) *unit.Proc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.procs[gameProcKey(kind, id)]
}

func (s *Server) stopGameInstance(kind, id string) {
	proc := s.gameProcFor(kind, id)
	if proc == nil || !proc.Running() {
		return
	}
	if _, _, _, _, console := gameBackend(kind); console {
		genStopCmd := gameStopCmd(kind)
		if genStopCmd != "" {
			_ = proc.WriteStdin(genStopCmd)
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) && proc.Running() {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	if proc.Running() {
		_ = proc.Stop(3 * time.Second)
	}
}

func gameStopCmd(kind string) string {
	switch kind {
	case "minecraft":
		return "stop\n"
	case "terraria":
		return "exit\n"
	}
	return ""
}

func (s *Server) handleGameStart(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	binFn, _, _, _, _ := gameBackend(kind)
	bin, err := binFn(prof.GameDir, prof.JavaPath)
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	proc := s.gameProc(kind, id)
	if proc.Running() {
		fail(w, http.StatusConflict, "already running")
		return
	}
	_, argsFn, _, _, _ := gameBackend(kind)
	if err := proc.Start(bin, argsFn(prof), prof.GameDir); err != nil {
		fail(w, http.StatusInternalServerError, "start: %v", err)
		return
	}
	time.Sleep(300 * time.Millisecond)
	writeJSON(w, http.StatusOK, s.gameView(prof))
}

func (s *Server) handleGameStop(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	s.stopGameInstance(kind, id)
	writeJSON(w, http.StatusOK, s.gameView(prof))
}

func (s *Server) handleGameRestart(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	s.stopGameInstance(kind, id)
	binFn, _, _, _, _ := gameBackend(kind)
	bin, err := binFn(prof.GameDir, prof.JavaPath)
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	_, argsFn, _, _, _ := gameBackend(kind)
	if err := s.gameProc(kind, id).Start(bin, argsFn(prof), prof.GameDir); err != nil {
		fail(w, http.StatusInternalServerError, "start: %v", err)
		return
	}
	time.Sleep(300 * time.Millisecond)
	writeJSON(w, http.StatusOK, s.gameView(prof))
}

func (s *Server) handleGameLogs(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	if _, ok := s.gameStore.Get(id); !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	s.writeLog(w, filepath.Join(s.paths.Logs, gameLogName(kind, id)+".log"), offset)
}

func (s *Server) handleGameStatus(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	prof, ok := s.gameStore.Get(id)
	if !ok {
		fail(w, http.StatusNotFound, "实例 %s/%s 不存在", kind, id)
		return
	}
	v := s.gameView(prof)
	st := s.gameProc(kind, id).Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"running": st.Running, "pid": st.PID, "startedAt": st.StartedAt,
		"exitAt": st.ExitAt, "lastError": st.LastError,
		"gameDir": prof.GameDir,
		"id":      v.ID, "name": v.Name, "kind": v.Kind, "port": v.Port,
	})
}

func (s *Server) autoStartGames() (started, failed []string) {
	if s.gameStore == nil {
		return nil, nil
	}
	for _, p := range s.gameStore.List() {
		if !p.AutoStart {
			continue
		}
		binFn, _, _, _, _ := gameBackend(p.Kind)
		bin, err := binFn(p.GameDir, p.JavaPath)
		if err != nil {
			failed = append(failed, p.Name+": "+err.Error())
			continue
		}
		if s.gameProc(p.Kind, p.ID).Running() {
			continue
		}
		_, argsFn, _, _, _ := gameBackend(p.Kind)
		if err := s.gameProc(p.Kind, p.ID).Start(bin, argsFn(p), p.GameDir); err != nil {
			failed = append(failed, p.Name+": "+err.Error())
			continue
		}
		started = append(started, p.Name)
	}
	return
}

func (s *Server) stopAllGames() {
	if s.gameStore == nil {
		return
	}
	for _, p := range s.gameStore.List() {
		s.stopGameInstance(p.Kind, p.ID)
	}
}
