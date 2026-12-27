// SteamCMD's very first run updates and restarts itself, which can cut a round
// short: the log stops early and "Success!" disappears even though the download
// continues. An update therefore feeds app_update rounds until the app exists
// (steamcmd resumes a partial download by itself) and trusts the on-disk app
// over the Success! marker.
package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	dstpkg "frpconsole/internal/dst"
	"frpconsole/internal/unit"
)

// dstAppID is Don't Starve Together Dedicated Server on Steam.
const dstAppID = 343050

// steamServerInstalled reports whether the dedicated server is already there.
func steamServerInstalled(dir string) bool {
	_, _, err := dstpkg.FindServer(dir)
	return err == nil
}

// steamRoundBudget gives a fresh install a few rounds so an interrupted first
// run can resume; a plain update only needs one.
func steamRoundBudget(installed bool) int {
	if installed {
		return 1
	}
	return steamMaxRounds
}

// steamRoundTimeout caps the download / validate round.
const steamRoundTimeout = 40 * time.Minute

// steamContinue decides whether another steamcmd round is worth starting. The
// on-disk app wins over the Success! marker, which a self-update can swallow;
// an interrupted fresh install gets another round, which resumes the download.
func steamContinue(round, budget int, installed bool, err error) (bool, string) {
	switch {
	case installed:
		return false, ""
	case round >= budget:
		return false, ""
	case err != nil:
		return true, "第 " + strconv.Itoa(round) + " 轮未正常结束，继续第 " + strconv.Itoa(round+1) +
			" 轮（steamcmd 会断点续传，已下载部分不会重来）"
	default:
		return true, "仍未检测到 Dedicated Server，继续第 " + strconv.Itoa(round+1) +
			" 轮（steamcmd 会断点续传，已下载部分不会重来）"
	}
}

// startSteamUpdate claims the single job slot and kicks off the rounds.
func (s *Server) startSteamUpdate(exe, dir string) error {
	if interp, missing := steamcmdMissingLoader(dir); missing {
		return errors.New(steamMissingLoaderHint(interp))
	}
	j := s.steam
	lf, _ := os.OpenFile(filepath.Join(s.paths.Logs, "steamcmd.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	installed := steamServerInstalled(dir)
	budget := steamRoundBudget(installed)
	if !j.begin(lf, budget, "准备") {
		_ = lf.Close()
		return errors.New("steamcmd 正在更新")
	}
	j.note("=== steamcmd update %s (%s) ===", time.Now().Format(time.RFC3339), dir)
	if installed {
		j.note("已检测到 Dedicated Server，直接校验更新")
	} else {
		j.note("未检测到 Dedicated Server，开始下载服务端")
	}
	go s.runSteamUpdate(j, exe, dir, budget)
	return nil
}

// runSteamUpdate runs install/update rounds until the app exists.
func (s *Server) runSteamUpdate(j *steamJob, exe, dir string, budget int) {
	var lastErr error
	for round := 1; round <= budget; round++ {
		j.setRound(round, "下载/校验")
		sawSuccess, err := s.runSteamRound(j, exe, dir,
			[]string{"+login", "anonymous", "+app_update", strconv.Itoa(dstAppID), "validate", "+quit"},
			steamRoundTimeout)
		lastErr = err
		nowInstalled := steamServerInstalled(dir)
		cont, why := steamContinue(round, budget, nowInstalled, err)
		if err != nil {
			j.note("第 %d 轮结束于错误：%v", round, err)
		} else if sawSuccess {
			j.note("第 %d 轮返回 Success!", round)
		}
		if !cont {
			if nowInstalled {
				j.note("Dedicated Server 已就绪")
				j.finish(nil, true)
				return
			}
			if err != nil {
				j.finish(err, false)
				return
			}
			j.finish(nil, false)
			return
		}
		j.note("%s", why)
	}
	j.finish(lastErr, steamServerInstalled(dir))
}

// runSteamRound streams one steamcmd invocation into the job and returns whether
// that round alone printed Success!.
func (s *Server) runSteamRound(j *steamJob, exe, dir string, args []string, timeout time.Duration) (bool, error) {
	mark := j.lineCount()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	j.setCancel(cancel)
	defer func() {
		cancel()
		j.clearCancel()
	}()
	cmd := unit.CommandContext(ctx, exe, args, dir)
	writer := steamWriter{job: j}
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err := cmd.Start(); err != nil {
		return false, err
	}
	err := cmd.Wait()
	j.flushPending()
	return j.sawSuccessSince(mark), err
}
