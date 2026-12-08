//go:build !slackmcp

package collector

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Public build: the test's Slack token is a token file (chmod 600) passed as --slack-token-file.
func (e *env) giveSlackToken(t *testing.T, dir string) {
	t.Helper()
	file := filepath.Join(dir, "slack-token")
	if err := os.WriteFile(file, []byte(slackToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.slackArgs = []string{"--slack-token-file", file}
}

// takeSlackToken leaves no Slack token: no --slack-token-file.
func (e *env) takeSlackToken(*testing.T) { e.slackArgs = nil }

// 공개판: 슬랙 토큰은 --slack-token-file → CHIRON_SLACK_TOKEN 두 가지뿐 — 다른 설정 파일은 읽지 않고, --slack-config 는 도움말에도 없다.
func TestNoSlackMCPInPublicBuild(t *testing.T) {
	home := t.TempDir()
	mcp := filepath.Join(home, ".slack", "config.json")
	if err := os.MkdirAll(filepath.Dir(mcp), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mcp, []byte(`{"userToken":"xox`+`p-from-mcp"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if tok, err := (slackTokenSource{}).read(""); !errors.Is(err, ErrNoSlackToken) || tok != "" {
		t.Fatalf("no file, no env: %q %v", tok, err)
	}
	if !strings.Contains(usage(), "--slack-token-file") || strings.Contains(usage(), "slack-config") {
		t.Errorf("usage:\n%s", usage())
	}
	var out, errOut bytes.Buffer
	if code := run(Options{}, []string{"slack", "--slack-config", mcp}, nil, &out, &errOut); code != 2 {
		t.Fatalf("--slack-config accepted: exit %d %s", code, errOut.String())
	}
}
