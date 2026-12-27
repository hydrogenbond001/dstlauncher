package web

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSteamWriterSplitsCarriageReturns(t *testing.T) {
	j := &steamJob{}
	w := steamWriter{job: j}
	// steamcmd paints progress with \r only; nothing would ever appear if we
	// waited for a newline.
	if _, err := w.Write([]byte("Downloading 40%\rDownloading 90%\rSuccess!\n")); err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("\r\r"))
	j.mu.Lock()
	lines := append([]string(nil), j.lines...)
	pending := j.pending
	j.mu.Unlock()
	if strings.Join(lines, "|") != "Downloading 40%|Downloading 90%|Success!" {
		t.Fatalf("lines = %v", lines)
	}
	if pending != "" {
		t.Fatalf("pending = %q, want drained", pending)
	}
}

func TestSteamJobFinishTrustsInstalledApp(t *testing.T) {
	j := &steamJob{}
	lf, err := os.Create(filepath.Join(t.TempDir(), "steamcmd.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !j.begin(lf, steamRoundBudget(false), "准备") {
		t.Fatal("begin refused")
	}
	j.note("%s", "Downloading 10%")
	if j.begin(lf, 1, "x") {
		t.Fatal("a second job must not start while one runs")
	}
	// No "Success!" line, but the app landed on disk: that is the first-run case
	// where SteamCMD restarted itself and ate the tail of the log.
	j.finish(nil, true)
	snap := j.snapshot()
	if snap["success"] != true || snap["error"] != "" {
		t.Fatalf("snapshot = %v", snap)
	}
	if !strings.Contains(strings.Join(snapLines(snap), "\n"), "按安装成功处理") {
		t.Fatalf("expected an explanation in the log: %v", snap["lines"])
	}

	// Nothing installed and no Success! → actionable error, not a silent pass.
	k := &steamJob{}
	if !k.begin(nil, steamRoundBudget(false), "准备") {
		t.Fatal("begin refused")
	}
	k.finish(nil, false)
	second := k.snapshot()
	if second["success"] != false || second["error"] == "" {
		t.Fatalf("snapshot = %v", second)
	}
	if !strings.Contains(second["error"].(string), "断点续传") {
		t.Fatalf("error = %v, want the resume hint", second["error"])
	}
}

func TestSteamJobSnapshotCarriesRoundInfo(t *testing.T) {
	j := &steamJob{}
	if !j.begin(nil, steamMaxRounds, "准备") {
		t.Fatal("begin refused")
	}
	j.setRound(2, "下载/校验")
	snap := j.snapshot()
	if snap["phase"] != "下载/校验" || snap["round"] != 2 || snap["rounds"] != steamMaxRounds {
		t.Fatalf("snapshot = %v", snap)
	}
	for i := 0; i < steamLines+50; i++ {
		j.note("line")
	}
	if got := len(snapLines(j.snapshot())); got != steamSnapLines {
		t.Fatalf("snapshot lines = %d, want the %d newest", got, steamSnapLines)
	}
	j.mu.Lock()
	buffered := len(j.lines)
	j.mu.Unlock()
	if buffered != steamLines {
		t.Fatalf("buffer = %d, want capped at %d", buffered, steamLines)
	}
}

func TestSteamRoundPlanning(t *testing.T) {
	if steamRoundBudget(true) != 1 || steamRoundBudget(false) != steamMaxRounds {
		t.Fatal("update = 1 round, fresh install gets retries")
	}
	if steamRoundTimeout <= time.Minute {
		t.Fatal("a download round needs a generous window")
	}
	cases := []struct {
		name      string
		round     int
		budget    int
		installed bool
		err       error
		want      bool
	}{
		{"fresh install continues", 1, 3, false, nil, true},
		{"installed stops", 1, 3, true, nil, false},
		{"budget spent stops", 3, 3, false, nil, false},
		{"interrupted fresh install retries", 1, 3, false, os.ErrClosed, true},
		{"failure on last round stops", 3, 3, false, os.ErrClosed, false},
		{"error after install stops", 1, 3, true, os.ErrClosed, false},
	}
	for _, c := range cases {
		cont, why := steamContinue(c.round, c.budget, c.installed, c.err)
		if cont != c.want {
			t.Errorf("%s: cont = %v, want %v", c.name, cont, c.want)
		}
		if c.want && !strings.Contains(why, "断点续传") {
			t.Errorf("%s: why = %q", c.name, why)
		}
		if !c.want && why != "" {
			t.Errorf("%s: unexpected why = %q", c.name, why)
		}
	}
}

// TestSteamUpdateFirstRunDownloads drives the whole flow against a fake
// steamcmd that mimics the real first run: progress printed with \r only, the
// app appearing during the first app_update round, and no "Success!" at all.
func TestSteamUpdateFirstRunDownloads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake steamcmd script uses sh")
	}
	s, _ := newTestServer(t)
	dir := s.paths.SteamCmd
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(dir, "runs.log")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> \"" + runs + "\"\n" +
		"printf 'Logging in using account: anonymous\\rUpdating 343050 - Downloading 55%%\\r'\n" +
		"case \"$*\" in\n" +
		"  *app_update*)\n" +
		"    app=\"$PWD/steamapps/common/Don't Starve Together Dedicated Server/bin\"\n" +
		"    mkdir -p \"$app\"\n" +
		"    touch \"$app/dontstarve_dedicated_server_nullrenderer\"\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"
	exe := filepath.Join(dir, "steamcmd.sh")
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.paths.Settings.SteamCmdDir = dir
	if steamServerInstalled(dir) {
		t.Fatal("fixture must start without an installed server")
	}

	if err := s.startSteamUpdate(exe, dir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var snap map[string]any
	for time.Now().Before(deadline) {
		snap = s.steam.snapshot()
		if snap["running"] == false {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if snap["running"] != false {
		t.Fatalf("job never finished: %v", snap)
	}
	if snap["success"] != true {
		t.Fatalf("first run without Success! must pass on the on-disk app: %v (err=%v)", snap["success"], snap["error"])
	}
	log, err := os.ReadFile(runs)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(log))
	if !strings.Contains(text, "+app_update 343050 validate") {
		t.Fatalf("expected a direct app_update round, got:\n%s", text)
	}
	if strings.Contains(text, "\n") {
		t.Fatalf("must start downloading directly in one round, got:\n%s", text)
	}
	joined := strings.Join(snapLines(snap), "\n")
	if !strings.Contains(joined, "Updating 343050 - Downloading 55%") {
		t.Fatalf("progress lines missing (the \\r bug): %q", joined)
	}
	if !strings.Contains(joined, "未检测到 Dedicated Server，开始下载服务端") || !strings.Contains(joined, "Dedicated Server 已就绪") {
		t.Fatalf("expected the detection and ready notes, got: %q", joined)
	}
	if strings.Contains(joined, "引导") || strings.Contains(joined, "自我更新") {
		t.Fatalf("bootstrap wording must be gone, got: %q", joined)
	}
	if _, kept := snap["phase"]; kept {
		t.Fatalf("phase = %v, want dropped once finished", snap["phase"])
	}
	stored, err := os.ReadFile(filepath.Join(s.paths.Logs, "steamcmd.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stored), "Downloading 55%") {
		t.Fatalf("log file missing progress:\n%s", stored)
	}
}

func TestSteamUpdateRejectsSecondRun(t *testing.T) {
	s, _ := newTestServer(t)
	if !s.steam.begin(nil, 1, "准备") {
		t.Fatal("begin refused")
	}
	err := s.startSteamUpdate("/nope/steamcmd.sh", s.paths.SteamCmd)
	if err == nil || !strings.Contains(err.Error(), "正在更新") {
		t.Fatalf("err = %v, want the busy message", err)
	}
}

func snapLines(snap map[string]any) []string {
	if lines, ok := snap["lines"].([]string); ok {
		return lines
	}
	return nil
}
