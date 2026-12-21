// Package unit supervises one child process: capture its output to a log file,
// report status, and stop it gracefully with a hard-kill fallback.
package unit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Proc struct {
	mu        sync.Mutex
	logPath   string
	cmd       *exec.Cmd
	running   bool
	stopping  bool
	stdin     io.WriteCloser
	pid       int
	startedAt time.Time
	exitAt    time.Time
	lastErr   string
	out       *tail
}

// tail is a bounded line ring of the child's recent output. The DST console
// window polls it, so a command's reply does not depend on re-reading logs.
type tail struct {
	mu    sync.Mutex
	lines []tailLine
	buf   string
	seq   uint64
}

type tailLine struct {
	seq  uint64
	text string
}

const (
	// The console window only needs recent output, not the whole log file.
	tailLines   = 400
	tailPending = 8 << 10
)

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf += string(p)
	for {
		i := strings.IndexByte(t.buf, '\n')
		if i < 0 {
			break
		}
		t.pushLocked(strings.TrimRight(t.buf[:i], "\r"))
		t.buf = t.buf[i+1:]
	}
	// Progress bars print with \r only; never let the partial line grow.
	if len(t.buf) > tailPending {
		t.pushLocked(t.buf)
		t.buf = ""
	}
	return len(p), nil
}

func (t *tail) pushLocked(line string) {
	t.seq++
	t.lines = append(t.lines, tailLine{seq: t.seq, text: line})
	if over := len(t.lines) - tailLines; over > 0 {
		t.lines = t.lines[over:]
	}
}

// Since returns the lines after seq plus the newest sequence number. A seq of 0
// (or a cursor already dropped) yields the last few lines as context.
func (t *tail) Since(seq uint64) ([]string, uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	latest := t.seq
	var out []string
	for _, l := range t.lines {
		if l.seq > seq {
			out = append(out, l.text)
		}
	}
	if seq == 0 && len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out, latest
}

// reset drops the ring when a new child starts, so the console never replays
// output from a previous run.
func (t *tail) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = nil
	t.buf = ""
}

type Status struct {
	Running   bool   `json:"running"`
	PID       int    `json:"pid,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
	ExitAt    string `json:"exitAt,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

func New(logPath string) *Proc {
	return &Proc{logPath: logPath, out: &tail{}}
}

func (p *Proc) Start(bin string, args []string, dir string) error {
	return p.StartEnv(bin, args, dir, nil)
}

// StartEnv starts the child with extra environment variables appended.
func (p *Proc) StartEnv(bin string, args []string, dir string, extraEnv []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		return errors.New("process already running")
	}
	if err := os.MkdirAll(filepath.Dir(p.logPath), 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(p.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	fmt.Fprintf(lf, "\n=== start %s: %s %v (cwd=%s) ===\n", time.Now().Format(time.RFC3339), filepath.Base(bin), args, dir)

	if p.out == nil {
		p.out = &tail{}
	}
	// A fresh run must not replay the previous run's console output.
	p.out.reset()
	tee := io.MultiWriter(lf, p.out)

	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Stdout = tee
	cmd.Stderr = tee
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		lf.Close()
		return err
	}
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		stdin.Close()
		lf.Close()
		p.lastErr = err.Error()
		return err
	}

	p.cmd = cmd
	p.stdin = stdin
	p.pid = cmd.Process.Pid
	p.running = true
	p.stopping = false
	p.startedAt = time.Now()
	p.exitAt = time.Time{}
	p.lastErr = ""
	go p.wait(lf)
	return nil
}

func (p *Proc) wait(lf *os.File) {
	err := p.cmd.Wait()
	lf.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = false
	p.stdin = nil
	p.exitAt = time.Now()
	if err != nil && !p.stopping {
		p.lastErr = err.Error()
	}
}

// Stop asks the process to exit, waits up to grace, then kills it.
func (p *Proc) Stop(grace time.Duration) error {
	p.mu.Lock()
	cmd := p.cmd
	if cmd == nil || !p.running {
		p.mu.Unlock()
		return nil
	}
	p.stopping = true
	p.mu.Unlock()

	_ = signalStop(cmd.Process.Pid)
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if !p.Running() {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = killTree(cmd.Process.Pid)
	_ = cmd.Process.Kill()
	for range 40 {
		if !p.Running() {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("process did not exit after kill")
}

// WriteStdin sends a console command (DST: "c_shutdown()") to the child.
func (p *Proc) WriteStdin(s string) error {
	p.mu.Lock()
	w := p.stdin
	p.mu.Unlock()
	if w == nil {
		return errors.New("process has no stdin")
	}
	_, err := io.WriteString(w, s)
	return err
}

func (p *Proc) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Tail returns the child's output lines after seq plus the newest cursor, which
// the caller passes back on the next poll (0 means "give me recent context").
func (p *Proc) Tail(seq uint64) ([]string, uint64) {
	if p.out == nil {
		return nil, 0
	}
	return p.out.Since(seq)
}

func (p *Proc) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := Status{
		Running:   p.running,
		PID:       p.pid,
		LastError: p.lastErr,
	}
	if !p.startedAt.IsZero() {
		st.StartedAt = p.startedAt.Format(time.RFC3339)
	}
	if !p.exitAt.IsZero() {
		st.ExitAt = p.exitAt.Format(time.RFC3339)
	}
	return st
}

// CommandContext builds a hidden, tree-killable child command.
func CommandContext(ctx context.Context, bin string, args []string, dir string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = sysProcAttr()
	return cmd
}
