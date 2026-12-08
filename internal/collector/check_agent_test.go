package collector

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/slackpull"
)

// 1시간 작업은 5분 확인 작업이 설치돼 올라가 있는지(ok | missing)를, 5분 확인은 자기가 check 라는 것을 머리글로 알린다.
func TestCollectorRunHeaders(t *testing.T) {
	loaded := true
	var printed []string
	old := launchctl
	launchctl = func(args ...string) error {
		printed = append(printed, strings.Join(args, " "))
		if !loaded {
			return errors.New("Could not find service")
		}
		return nil
	}
	t.Cleanup(func() { launchctl = old })

	hourly := func(goos string) []string {
		t.Helper()
		chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
		e := newEnv(t, standardSlack().server(t), chiron.server(t))
		e.o.GOOS = goos
		if code, out, errOut := e.run(t); code != 0 {
			t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
		}
		return chiron.runs
	}
	onlyRun := func(runs []string, want string) {
		t.Helper()
		if len(runs) == 0 {
			t.Fatal("no chiron calls")
		}
		for _, r := range runs {
			if r != want {
				t.Fatalf("headers %q, want %q (all %v)", r, want, runs)
			}
		}
	}

	// plist 없음 → missing (launchctl 은 묻지도 않는다).
	onlyRun(hourly("darwin"), "hourly missing")
	if len(printed) != 0 {
		t.Fatalf("launchctl asked without a plist: %v", printed)
	}

	// plist 있고 launchd 에 올라가 있음 → ok. plist 만 있고 안 올라감 → missing.
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, standardSlack().server(t), chiron.server(t))
	e.o.GOOS = "darwin"
	if err := os.MkdirAll(filepath.Dir(checkAgentPath(e.o.Home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(checkAgentPath(e.o.Home), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := e.run(t); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	onlyRun(chiron.runs, "hourly ok")
	if len(printed) != 1 || !strings.HasSuffix(printed[0], "/"+CheckAgentLabel) || !strings.HasPrefix(printed[0], "print gui/") {
		t.Fatalf("launchctl calls %v", printed)
	}
	loaded, chiron.runs = false, nil
	if code, _, _ := e.run(t); code != 0 {
		t.Fatal("hourly run failed")
	}
	onlyRun(chiron.runs, "hourly missing")

	// 맥이 아니면 판정하지 않는다.
	onlyRun(hourly("linux"), "hourly ")

	// 5분 확인 → check, 작업 상태는 보내지 않는다.
	chiron.runs = nil
	if code, out, errOut := e.run(t, "--check"); code != 0 {
		t.Fatalf("check exit %d\n%s\n%s", code, out, errOut)
	}
	onlyRun(chiron.runs, "check ")
}
