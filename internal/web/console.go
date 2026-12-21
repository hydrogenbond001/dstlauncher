// The DST dedicated server reads Lua console commands from stdin, and the panel
// already pipes that stdin (stop sends c_shutdown()). These handlers expose the
// same channel as a small terminal plus a tail of the shard's output.
package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/store"
	"frpconsole/internal/unit"
)

// consoleCommandMax keeps a single Lua line sane.
const consoleCommandMax = 512

// dstShardProcFor resolves the running process for one shard without creating a
// new entry, so polling a stopped server stays cheap.
func (s *Server) dstShardProcFor(id, shard string) (string, *unit.Proc) {
	key := "dst:" + id + ":" + shard
	s.mu.Lock()
	proc := s.procs[key]
	s.mu.Unlock()
	return key, proc
}

// consoleShard picks the shard the terminal talks to: the named one, or the
// master when the caller left it blank (falls back to the only shard).
func consoleShard(shards []dstpkg.Shard, name string) (dstpkg.Shard, error) {
	name = strings.TrimSpace(name)
	for _, sh := range shards {
		if name == "" {
			continue
		}
		if strings.EqualFold(sh.Name, name) {
			return sh, nil
		}
	}
	if name != "" {
		return dstpkg.Shard{}, fmt.Errorf("没有名为 %q 的世界", name)
	}
	for _, sh := range shards {
		if sh.IsMaster {
			return sh, nil
		}
	}
	if len(shards) > 0 {
		return shards[0], nil
	}
	return dstpkg.Shard{}, errors.New("集群目录里没有可识别的世界")
}

// handleDSTConsoleSend writes one Lua line to a running shard's stdin.
func (s *Server) handleDSTConsoleSend(w http.ResponseWriter, r *http.Request) {
	p, err := s.dstInstance(r)
	if err != nil {
		fail(w, http.StatusNotFound, "%v", err)
		return
	}
	var req struct {
		Shard   string `json:"shard"`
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
	shard, proc, err := s.consoleTarget(p, req.Shard)
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	if err := proc.WriteStdin(cmd + "\n"); err != nil {
		fail(w, http.StatusBadRequest, "指令发送失败: %v", err)
		return
	}
	_, seq := proc.Tail(0)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"shard":   shard.Name,
		"command": cmd,
		"seq":     seq,
		"sentAt":  time.Now().Format(time.RFC3339),
	})
}

// handleDSTConsoleTail returns the shard output since a cursor.
func (s *Server) handleDSTConsoleTail(w http.ResponseWriter, r *http.Request) {
	p, err := s.dstInstance(r)
	if err != nil {
		fail(w, http.StatusNotFound, "%v", err)
		return
	}
	since := uint64(0)
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			fail(w, http.StatusBadRequest, "since 必须是数字")
			return
		}
		since = n
	}
	shard, proc, err := s.consoleTarget(p, r.URL.Query().Get("shard"))
	if err != nil {
		// An idle terminal is normal: report it instead of failing the poll.
		writeJSON(w, http.StatusOK, map[string]any{
			"running": false, "lines": []string{}, "next": since, "message": err.Error(),
		})
		return
	}
	lines, next := proc.Tail(since)
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, strings.TrimRight(ansiRE.ReplaceAllString(line, ""), "\r"))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"running": proc.Running(),
		"shard":   shard.Name,
		"lines":   out,
		"next":    next,
	})
}

// consoleTarget refuses anything that is not currently able to read a command.
func (s *Server) consoleTarget(p store.DSTProfile, name string) (dstpkg.Shard, *unit.Proc, error) {
	shards, err := dstpkg.DetectShards(p.ClusterDir)
	if err != nil {
		return dstpkg.Shard{}, nil, err
	}
	shard, err := consoleShard(shards, name)
	if err != nil {
		return dstpkg.Shard{}, nil, err
	}
	_, proc := s.dstShardProcFor(p.ID, shard.Name)
	if proc == nil || !proc.Running() {
		return shard, nil, fmt.Errorf("%s 未在运行", shard.Name)
	}
	return shard, proc, nil
}

func cleanConsoleCommand(raw string) (string, error) {
	cmd := strings.TrimSpace(raw)
	if cmd == "" {
		return "", errors.New("指令为空")
	}
	if strings.ContainsAny(cmd, "\n\r") {
		return "", errors.New("一次只能发送一条指令（不能包含换行）")
	}
	if len(cmd) > consoleCommandMax {
		return "", fmt.Errorf("指令过长（上限 %d 字符）", consoleCommandMax)
	}
	return cmd, nil
}
