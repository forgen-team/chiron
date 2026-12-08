package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// 맥 알림(v5 ⑦): 수집기가 현지 시각 09:00 이후 처음 돌 때 하루 한 번, chiron 에서 하루 요약(수만)을 받아
// 맥 알림으로 띄운다. 5분 확인 작업(--check)과 1시간 수집 둘 다 부르고, 오늘 보낸 표시(notify.json)와
// 잠금 파일로 한 번만 띄운다. 켜고 끄기는 연결 화면(서버 설정) — 꺼져 있으면 서버가 보낼 것 없음을 준다.

// dailyHour is the local hour from which the daily summary is shown.
const dailyHour = 9

// notifyStateFile sits next to collector.json (0600, 0700 folder — savePrivateJSON).
const notifyStateFile = "notify.json"

// notifyLockStale: a lock older than this is from a run that died.
const notifyLockStale = 10 * time.Minute

// maxNotifyText caps one notification line (runes).
const maxNotifyText = 200

type notifyState struct {
	DailySummarySent string `json:"dailySummarySent"` // YYYY-MM-DD, local
}

// Notifier shows one notification. nil = no notifications (not a Mac, or tests).
type Notifier func(title, body string) error

// osascriptPath is the system AppleScript runner.
const osascriptPath = "/usr/bin/osascript"

// notifyScript is fixed: the title and body reach AppleScript as argv items, never as
// script text, so no text can end the string and run its own AppleScript.
var notifyScript = []string{
	"on run argv",
	"display notification (item 2 of argv) with title (item 1 of argv)",
	"end run",
}

// runCommand runs a local program without a shell.
func runCommand(name string, args ...string) error { return exec.Command(name, args...).Run() }

// notifierFor is the Mac notifier, or nil anywhere else.
func notifierFor(goos string, run func(name string, args ...string) error) Notifier {
	if goos != "darwin" {
		return nil
	}
	return func(title, body string) error {
		args := make([]string, 0, 2*len(notifyScript)+3)
		for _, line := range notifyScript {
			args = append(args, "-e", line)
		}
		args = append(args, "--", notifyText(title), notifyText(body))
		return run(osascriptPath, args...)
	}
}

// notifyText keeps one plain line: control characters become spaces, at most maxNotifyText runes.
func notifyText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxNotifyText {
		s = string(r[:maxNotifyText])
	}
	return strings.TrimSpace(s)
}

// DailySummary is GET /v1/collect/daily-summary.
func (c *Chiron) DailySummary(ctx context.Context) (store.DailySummary, error) {
	var out store.DailySummary
	err := c.do(ctx, http.MethodGet, "daily-summary", nil, &out)
	return out, err
}

// dailyNotify shows today's summary once, from dailyHour local time. A failure only logs —
// collection goes on.
func dailyNotify(ctx context.Context, o Options, chiron *Chiron, cfgPath string, stdout, stderr io.Writer) {
	if o.Notify == nil {
		return
	}
	now := o.Now()
	if now.Hour() < dailyHour {
		return
	}
	today := now.Format(time.DateOnly)
	path := filepath.Join(filepath.Dir(cfgPath), notifyStateFile)
	if readNotifyState(path).DailySummarySent == today {
		return
	}
	unlock, ok := lockFile(path + ".lock")
	if !ok {
		return // another run is on it
	}
	defer unlock()
	if readNotifyState(path).DailySummarySent == today {
		return
	}
	ts := now.Format(time.RFC3339)
	logFail := func(err error) {
		fmt.Fprintf(stderr, "%s chiron collect slack: %s\n", ts, i18n.T("collector.daily_failed", err))
	}
	sum, err := chiron.DailySummary(ctx)
	switch {
	case errors.Is(err, ErrChironMissing): // 이 기능이 없는 chiron
		return
	case err != nil:
		logFail(err)
		return
	case !sum.Send && sum.Reason == store.DailySummaryOff: // 꺼짐: 오늘 표시를 남기지 않아 켜면 그날 온다
		return
	}
	if sum.Send {
		// 수만 넣는다 — 이름은 서버도 보내지 않고, 잠금 화면에 보이는 알림에도 넣지 않는다.
		if err := o.Notify(i18n.T("collector.daily_title"), i18n.T("collector.daily_body", sum.Care, sum.OneOnOnes, sum.Promises)); err != nil {
			logFail(err)
		} else {
			fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts, i18n.T("collector.daily_sent"))
		}
	}
	if err := savePrivateJSON(path, notifyState{DailySummarySent: today}); err != nil {
		logFail(err)
	}
}

func readNotifyState(path string) notifyState {
	var s notifyState
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s) // a broken file reads as 'not sent'
	}
	return s
}

// lockFile takes path with O_EXCL (the hourly run and the 5-minute check can start
// together, e.g. both RunAtLoad at login). A lock left by a dead run is taken over.
func lockFile(path string) (func(), bool) {
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(path) }, true
		}
		info, serr := os.Stat(path)
		if !errors.Is(err, os.ErrExist) || serr != nil || time.Since(info.ModTime()) < notifyLockStale {
			return nil, false
		}
		_ = os.Remove(path)
	}
	return nil, false
}
