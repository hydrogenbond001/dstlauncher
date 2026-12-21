package unit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTailSplitsLinesAndTracksCursor(t *testing.T) {
	tr := &tail{}
	fmt.Fprint(tr, "one\r\ntwo\r")
	fmt.Fprint(tr, "\nthree\nfour\n")
	lines, next := tr.Since(0)
	if strings.Join(lines, "|") != "one|two|three|four" {
		t.Fatalf("lines = %v", lines)
	}
	lines, after := tr.Since(next)
	if len(lines) != 0 || after != next {
		t.Fatalf("no new output expected, got %v / %d", lines, after)
	}
	fmt.Fprint(tr, "five\n")
	lines, _ = tr.Since(next)
	if len(lines) != 1 || lines[0] != "five" {
		t.Fatalf("delta = %v", lines)
	}
}

func TestTailFirstReadIsContextSized(t *testing.T) {
	tr := &tail{}
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(tr, "line-%d\n", i)
	}
	lines, next := tr.Since(0)
	if len(lines) != 20 || lines[len(lines)-1] != "line-60" {
		t.Fatalf("since(0) should return recent context, got %d lines ending %v", len(lines), lines)
	}
	if next != 60 {
		t.Fatalf("next = %d", next)
	}
	// A cursor older than the ring still returns what is left, never an error.
	lines, _ = tr.Since(0)
	if len(lines) == 0 {
		t.Fatal("stale cursor dropped every line")
	}
}

func TestTailCapsMemory(t *testing.T) {
	tr := &tail{}
	for i := 0; i < tailLines+250; i++ {
		fmt.Fprintf(tr, "l%d\n", i)
	}
	if len(tr.lines) != tailLines {
		t.Fatalf("ring size = %d, want %d", len(tr.lines), tailLines)
	}
	// A stream without newlines (progress bars) must not grow unbounded.
	chunk := strings.Repeat("x", tailPending+10)
	fmt.Fprint(tr, chunk)
	if len(tr.buf) != 0 {
		t.Fatalf("partial line kept (%d bytes), want flushed", len(tr.buf))
	}
}

func TestTailResetDropsHistory(t *testing.T) {
	tr := &tail{}
	fmt.Fprint(tr, "old\n")
	tr.reset()
	if lines, _ := tr.Since(0); len(lines) != 0 {
		t.Fatalf("reset left %v", lines)
	}
}

// TestProcTailStdinRoundTrip proves the console path end to end: a line written
// to stdin comes back through the output ring and the log file.
func TestProcTailStdinRoundTrip(t *testing.T) {
	bin, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("cat not available")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "proc.log")
	p := New(logPath)
	if err := p.Start(bin, nil, dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Stop(time.Second) }()

	if err := p.WriteStdin("c_save()\n"); err != nil {
		t.Fatalf("WriteStdin: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var lines []string
	for time.Now().Before(deadline) {
		lines, _ = p.Tail(0)
		if len(lines) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(lines) == 0 || lines[len(lines)-1] != "c_save()" {
		t.Fatalf("tail = %v, want the echoed command", lines)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "c_save()") {
		t.Fatalf("log file missing console output:\n%s", data)
	}
}
