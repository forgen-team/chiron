//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/config"
)

// chiron --demo, end to end: the example team is served from a throwaway folder (gone after the
// run), the real data folder is not touched, AI calls stop with the demo message, and nothing
// can be collected.
func TestRunDemoLeavesRealDataAlone(t *testing.T) {
	real := t.TempDir()
	sentinel := filepath.Join(real, "chiron.db")
	if err := os.WriteFile(sentinel, []byte("real data"), 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()

	done := make(chan error, 1)
	go func() {
		done <- run(config.Config{Demo: true, DataDir: real, Port: port, Model: "sonnet", Concurrency: 1})
	}()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitHealthy(t, base)

	var list struct {
		Members []struct{ ID, DisplayName string }
	}
	get(t, base+"/v1/members", &list)
	members := list.Members
	if len(members) != 4 {
		t.Fatalf("%d members in the demo", len(members))
	}
	var status struct {
		Demo   bool `json:"demo"`
		Claude struct{ Ready bool }
		Steps  []string
	}
	get(t, base+"/v1/status", &status)
	if !status.Demo || status.Claude.Ready {
		t.Errorf("status %+v", status)
	}

	// 후보 뽑기(AI)는 막히고, 슬랙·GitHub 수집은 열리지 않는다.
	extracts := 0
	for _, m := range members {
		if m.DisplayName != "Jordan Park" && m.DisplayName != "박지훈" { // 기록 단계 팀원(예시 팀은 서버 언어로: 기본 영어)
			continue
		}
		var held struct {
			Meetings []struct{ ID, Status string }
		}
		get(t, base+"/v1/members/"+m.ID+"/meetings", &held)
		for _, mt := range held.Meetings {
			if mt.Status != "held" {
				continue
			}
			extracts++
			code, body := send(t, http.MethodPost, base+"/v1/meetings/"+mt.ID+"/extract", `{}`)
			if code != http.StatusServiceUnavailable || !strings.Contains(body, `"key":"status.demo"`) {
				t.Errorf("extract in the demo → %d %s", code, body)
			}
		}
	}
	if extracts != 1 {
		t.Fatalf("tried the AI on %d meetings, want the one recorded-but-not-extracted meeting", extracts)
	}
	for _, c := range []struct{ method, path string }{{http.MethodGet, "/v1/collect/slack/targets"}, {http.MethodPost, "/v1/collect/slack/messages"},
		{http.MethodPost, "/v1/slack/fetch"}, {http.MethodPost, "/v1/slack/collector-token"}, {http.MethodPut, "/v1/cx/settings"}} {
		if code, body := send(t, c.method, base+c.path, `{}`); code != http.StatusForbidden || !strings.Contains(body, "DEMO_MODE") {
			t.Errorf("%s %s in the demo → %d %s", c.method, c.path, code, body)
		}
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "chiron-demo-") {
		t.Fatalf("demo folder while running: %v", entries)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run did not stop")
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("demo folder left behind: %v", entries)
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "real data" {
		t.Errorf("real database changed: %q %v", b, err)
	}
	if entries, _ := os.ReadDir(real); len(entries) != 1 {
		t.Errorf("real data folder gained files: %v", entries)
	}
}

func waitHealthy(t *testing.T, base string) {
	t.Helper()
	for range 100 {
		if resp, err := http.Get(base + "/v1/health"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("demo server did not come up")
}

func get(t *testing.T, url string, into any) {
	t.Helper()
	code, body := send(t, http.MethodGet, url, "")
	if code != http.StatusOK {
		t.Fatalf("GET %s → %d %s", url, code, body)
	}
	if err := json.Unmarshal([]byte(body), into); err != nil {
		t.Fatalf("GET %s: %v (%s)", url, err, body)
	}
}

func send(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
