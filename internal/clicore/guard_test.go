package clicore

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The helper is this test binary started again by TestChildDiesWithParent: it
// runs one CLI call (a shell that starts a long sleep and waits) and blocks.
func TestGuardHelperProcess(t *testing.T) {
	pidFile := os.Getenv("CLICORE_GUARD_PIDFILE")
	if pidFile == "" {
		t.Skip("helper for TestChildDiesWithParent")
	}
	p, err := NewProc("/bin/sh", filepath.Dir(pidFile), nil, BaseEnvKeys...)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = p.Run(context.Background(), []string{"-c", `sleep 60 & echo $! > "$0"; wait`, pidFile}, "", nil)
}

// 3라운드 N6: 서버를 kill -9 로 끝내도 claude(와 그것이 띄운 것)가 남아 호출을 끝까지 하지 않는다.
func TestChildDiesWithParent(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	helper := exec.Command(os.Args[0], "-test.run=^TestGuardHelperProcess$")
	helper.Env = append(os.Environ(), "CLICORE_GUARD_PIDFILE="+pidFile)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill(); _ = helper.Wait() })

	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0; {
		if b, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(b)) != "" {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if time.Now().After(deadline) {
			t.Fatal("the CLI did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("grandchild %d not running: %v", pid, err)
	}

	if err := helper.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()
	for deadline := time.Now().Add(5 * time.Second); ; {
		if err := syscall.Kill(pid, 0); err != nil {
			return // gone
		}
		if time.Now().After(deadline) {
			t.Fatalf("grandchild %d still running 5s after the parent was killed", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A missing CLI is still reported as an *exec.Error (Finish → "<provider> missing"), not as a shell exit 127.
func TestGuardKeepsMissingBinaryError(t *testing.T) {
	p := Proc{Bin: filepath.Join(t.TempDir(), "no-such-cli"), TempBase: t.TempDir()}
	_, _, err := p.Run(context.Background(), nil, "", nil)
	if err == nil {
		t.Fatal("want an error")
	}
	ctx := context.Background()
	if _, ae := Finish(ctx, ctx, testCodes, err, "", ok); ae == nil || ae.Code != testCodes.Missing {
		t.Fatalf("missing CLI: %v → %+v", err, ae)
	}
}

// stdin reaches the CLI through the guard, and its exit status comes back.
func TestGuardPassesStdinAndStatus(t *testing.T) {
	p := shProc(t)
	out, _, err := p.Run(context.Background(), []string{"-c", `cat; exit 3`}, "hello", nil)
	if string(out) != "hello" {
		t.Fatalf("stdout %q", out)
	}
	var ee *exec.ExitError
	if !asExit(err, &ee) || ee.ExitCode() != 3 {
		t.Fatalf("exit: %v", err)
	}
}

func asExit(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError)
	if ok {
		*target = e
	}
	return ok
}
