package collector

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

type shown struct{ title, body string }

// fakeNotifier records notifications instead of running osascript.
func fakeNotifier(got *[]shown) Notifier {
	return func(title, body string) error {
		*got = append(*got, shown{title, body})
		return nil
	}
}

func at(day, hour, minute int) func() time.Time {
	return func() time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }
}

// notifyRun calls dailyNotify once against chiron at the given local time.
func notifyRun(t *testing.T, e env, chiron string, now func() time.Time) {
	t.Helper()
	o := e.o
	o.Now = now
	var out, errOut bytes.Buffer
	dailyNotify(context.Background(), o, &Chiron{Target: chiron, token: chironToken}, e.cfgPath, &out, &errOut)
	if errOut.Len() > 0 {
		t.Fatalf("stderr %q", errOut.String())
	}
}

// 09:00 전에는 chiron 에 묻지도 않고, 09:00 이후 처음 한 번만 띄우고, 다음 날 다시 한 번.
// 문구는 수만 — 서버가 무엇을 더 보내도 이름·글은 알림에 들어가지 않는다.
func TestDailyNotifyOnceFromNine(t *testing.T) {
	chiron := &fakeChiron{daily: &store.DailySummary{Send: true, Date: "2026-12-03", Care: 3, OneOnOnes: 1, Promises: 2}}
	e := newEnv(t, "", chiron.server(t))
	var got []shown
	e.o.Notify = fakeNotifier(&got)
	srv := e.chironTarget(t)

	notifyRun(t, e, srv, at(3, 8, 59))
	if chiron.dailyCalls != 0 || len(got) != 0 {
		t.Fatalf("before 09:00: calls %d shown %v", chiron.dailyCalls, got)
	}
	notifyRun(t, e, srv, at(3, 9, 0))
	want := []shown{{"chiron · 하루 요약", "챙길 사람 3명 · 오늘 1:1 1건 · 바뀐 약속 2건"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shown %v", got)
	}
	notifyRun(t, e, srv, at(3, 9, 5))
	notifyRun(t, e, srv, at(3, 17, 0))
	if chiron.dailyCalls != 1 || len(got) != 1 {
		t.Fatalf("again the same day: calls %d shown %v", chiron.dailyCalls, got)
	}
	notifyRun(t, e, srv, at(4, 9, 3))
	if chiron.dailyCalls != 2 || len(got) != 2 {
		t.Fatalf("next day: calls %d shown %v", chiron.dailyCalls, got)
	}
	if info, err := os.Stat(filepath.Join(filepath.Dir(e.cfgPath), notifyStateFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file %v %v", info, err)
	}
}

// 서버가 (잘못해서) 이름·글을 함께 보내도 알림에는 수만 들어간다 — 잠금 화면에 보이므로.
func TestDailyNotifyCarriesNoNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"send":true,"care":2,"oneOnOnes":1,"promises":0,"memberName":"지은","names":["민수"],"title":"리뷰 주기 공유"}`)
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t, "", srv.URL)
	var got []shown
	e.o.Notify = fakeNotifier(&got)
	notifyRun(t, e, srv.URL, at(3, 9, 0))
	if len(got) != 1 || got[0].body != "챙길 사람 2명 · 오늘 1:1 1건 · 바뀐 약속 0건" {
		t.Fatalf("shown %v", got)
	}
	for _, name := range []string{"지은", "민수", "리뷰"} {
		if strings.Contains(got[0].title+got[0].body, name) {
			t.Fatalf("%q in %v", name, got[0])
		}
	}
}

func (e env) chironTarget(t *testing.T) string {
	t.Helper()
	cfg, err := LoadConfig(e.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Target
}

// 꺼짐: 띄우지 않고 오늘 표시도 남기지 않는다(켜면 그날 다음 실행에 온다). 모두 0: 띄우지 않고 오늘은 끝.
// chiron 이 이 기능을 모르면(404) 조용히 넘어간다.
func TestDailyNotifyOffEmptyAndOldServer(t *testing.T) {
	chiron := &fakeChiron{daily: &store.DailySummary{Reason: store.DailySummaryOff}}
	e := newEnv(t, "", chiron.server(t))
	var got []shown
	e.o.Notify = fakeNotifier(&got)
	srv := e.chironTarget(t)
	notifyRun(t, e, srv, at(3, 9, 0))
	notifyRun(t, e, srv, at(3, 9, 5))
	if chiron.dailyCalls != 2 || len(got) != 0 {
		t.Fatalf("off: calls %d shown %v", chiron.dailyCalls, got)
	}
	chiron.daily = &store.DailySummary{Send: true, Care: 1}
	notifyRun(t, e, srv, at(3, 10, 0))
	if len(got) != 1 {
		t.Fatalf("turned on later that day: %v", got)
	}

	empty := &fakeChiron{daily: &store.DailySummary{Reason: store.DailySummaryEmpty}}
	e2 := newEnv(t, "", empty.server(t))
	var got2 []shown
	e2.o.Notify = fakeNotifier(&got2)
	notifyRun(t, e2, e2.chironTarget(t), at(3, 9, 0))
	notifyRun(t, e2, e2.chironTarget(t), at(3, 9, 5))
	if empty.dailyCalls != 1 || len(got2) != 0 {
		t.Fatalf("empty: calls %d shown %v", empty.dailyCalls, got2)
	}

	old := &fakeChiron{}
	e3 := newEnv(t, "", old.server(t))
	var got3 []shown
	e3.o.Notify = fakeNotifier(&got3)
	notifyRun(t, e3, e3.chironTarget(t), at(3, 9, 0))
	if old.dailyCalls != 1 || len(got3) != 0 {
		t.Fatalf("old server: calls %d shown %v", old.dailyCalls, got3)
	}
}

// 맥이 아니면 알리미가 없다(아무것도 하지 않음). 맥에서는 고정된 AppleScript 세 줄 + "--" + 제목·본문을
// argv 로만 넘긴다 — 따옴표·백슬래시·AppleScript 조각이 스크립트에 들어가지 않고, 줄바꿈 같은 제어 문자는 공백.
func TestNotifierEscapes(t *testing.T) {
	if notifierFor("linux", func(string, ...string) error { t.Fatal("ran a command off the Mac"); return nil }) != nil {
		t.Fatal("a notifier off the Mac")
	}
	var name string
	var args []string
	n := notifierFor("darwin", func(n string, a ...string) error { name, args = n, a; return nil })
	title := `x" & (do shell script "touch /tmp/pwned") & "`
	body := "a\\\"b\nend run\r\x07" + strings.Repeat("가", 300)
	if err := n(title, body); err != nil {
		t.Fatal(err)
	}
	if name != "/usr/bin/osascript" {
		t.Fatalf("program %q", name)
	}
	want := []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", "--"}
	if !reflect.DeepEqual(args[:len(want)], want) || len(args) != len(want)+2 {
		t.Fatalf("args %q", args)
	}
	if args[7] != title {
		t.Fatalf("title changed %q", args[7])
	}
	if got := args[8]; strings.ContainsAny(got, "\n\r\x07") || !strings.HasPrefix(got, "a\\\"b end run") || len([]rune(got)) > maxNotifyText {
		t.Fatalf("body %q", got)
	}
	for _, line := range notifyScript {
		if strings.Contains(line, "pwned") || strings.Contains(line, `"`) {
			t.Fatalf("user text or a string literal in the script: %q", line)
		}
	}
}

// 1시간 수집과 5분 확인이 함께 떠도(로그인 때 둘 다 RunAtLoad) 한 번만: 다른 실행의 잠금이 있으면 넘어가고,
// 죽은 실행이 남긴 오래된 잠금은 이어받는다.
func TestDailyNotifyLock(t *testing.T) {
	chiron := &fakeChiron{daily: &store.DailySummary{Send: true, Care: 2}}
	e := newEnv(t, "", chiron.server(t))
	var got []shown
	e.o.Notify = fakeNotifier(&got)
	lock := filepath.Join(filepath.Dir(e.cfgPath), notifyStateFile+".lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	notifyRun(t, e, e.chironTarget(t), at(3, 9, 0))
	if chiron.dailyCalls != 0 || len(got) != 0 {
		t.Fatalf("with another run's lock: calls %d shown %v", chiron.dailyCalls, got)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	notifyRun(t, e, e.chironTarget(t), at(3, 9, 5))
	if len(got) != 1 {
		t.Fatalf("stale lock: %v", got)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("lock left behind: %v", err)
	}
}

// 실제 실행 경로: 5분 확인(--check)과 1시간 수집이 둘 다 하루 요약을 묻고, 둘을 합쳐 한 번만 띄운다.
func TestCheckAndHourlyShowTheSummaryOnce(t *testing.T) {
	slack, chiron := standardSlack(), &fakeChiron{daily: &store.DailySummary{Send: true, Care: 1, OneOnOnes: 2, Promises: 0}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	var got []shown
	e.o.Notify = fakeNotifier(&got)
	if code, out, errOut := e.run(t, "--check"); code != 0 || !strings.Contains(out, "하루 요약을 맥 알림으로 띄웠어요") {
		t.Fatalf("check: exit %d\n%s\n%s", code, out, errOut)
	}
	if code, out, errOut := e.run(t); code != 0 {
		t.Fatalf("hourly: exit %d\n%s\n%s", code, out, errOut)
	}
	if chiron.dailyCalls != 1 || len(got) != 1 || got[0].body != "챙길 사람 1명 · 오늘 1:1 2건 · 바뀐 약속 0건" {
		t.Fatalf("calls %d shown %v", chiron.dailyCalls, got)
	}
}
