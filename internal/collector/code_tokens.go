package collector

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// 코드 호스트 토큰(027). 토큰은 맥 밖으로 나가지 않고 chiron 서버에도 두지 않는다 — 각 호스트 API 의 Authorization 머리글에만 쓴다.
// 찾는 순서: 환경 변수(CHIRON_GITHUB_TOKEN·CHIRON_GITLAB_TOKEN·CHIRON_BITBUCKET_TOKEN)
//   → 데이터 폴더의 0600 파일(github-token·gitlab-token·bitbucket-token, 남이 읽을 수 있으면 거절)
//   → 이미 로그인한 CLI 재사용(GitHub `gh auth token --hostname <host>`, GitLab `glab config get token --host <host>`).
// CLI 는 PATH 에서 찾은 경우에만, 고정 인자로, 5초 안에, 출력은 validToken 을 통과한 한 줄만 쓴다.
// Bitbucket 은 공식 CLI 가 없어 환경 변수·파일만.

// Token environment variables of the GitLab and Bitbucket collectors (GitHubTokenEnv is in github.go).
const (
	GitLabTokenEnv    = "CHIRON_GITLAB_TOKEN"
	BitbucketTokenEnv = "CHIRON_BITBUCKET_TOKEN"
)

// cliTimeout bounds one CLI token call.
const cliTimeout = 5 * time.Second

// errNoCLI: the CLI is not on PATH (or gave no usable token).
var errNoCLI = errors.New("collector: no CLI token")

// RunCLI runs a fixed CLI command and returns its standard output (tests replace it; nil = no CLI).
type RunCLI func(ctx context.Context, name string, args ...string) ([]byte, error)

// cliDirs are where Homebrew puts gh·glab — launchd's PATH (the hourly run) has neither.
var cliDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// findCLI: the binary on PATH, else in cliDirs.
func findCLI(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	for _, dir := range cliDirs {
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return path, nil
		}
	}
	return "", errNoCLI
}

// execCLI is the real RunCLI: only a binary found on PATH (or Homebrew's directory), no shell, 5 seconds at most, stdout only.
func execCLI(ctx context.Context, name string, args ...string) ([]byte, error) {
	path, err := findCLI(name)
	if err != nil {
		return nil, errNoCLI
	}
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout = &out
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
	if err := cmd.Run(); err != nil {
		return nil, errNoCLI
	}
	return out.Bytes(), nil
}

// cliTokenCommand is the fixed command that prints the CLI's stored token for host ("" = none for that kind).
func cliTokenCommand(kind, host string) (string, []string) {
	switch kind {
	case store.HostGitHub:
		return "gh", []string{"auth", "token", "--hostname", orCloud(host, "github.com")}
	case store.HostGitLab:
		// [가설] glab 에는 문서화된 `auth token` 이 없다. 설정 키 token 을 호스트별로 읽는 `config get token --host` 를 쓴다
		// (키체인에 둔 토큰이면 빈 출력 → 토큰 없음으로 본다).
		return "glab", []string{"config", "get", "token", "--host", orCloud(host, "gitlab.com")}
	}
	return "", nil
}

func orCloud(host, cloud string) string {
	if host == "" {
		return cloud
	}
	return host
}

// codeTokenSource names where each kind's token can live.
type codeTokenSource struct {
	env       string
	file      string
	unreadKey string // i18n key: the file could not be read
	openKey   string // i18n key: the file is readable by others
	badKey    string // i18n key: not a token ("" = validToken's own message)
	label     string // GitLab | Bitbucket
}

func (o Options) codeTokenSource(kind string) codeTokenSource {
	switch kind {
	case store.HostGitLab:
		return codeTokenSource{GitLabTokenEnv, o.GitLabTokenPath, "collector.code_token_unreadable", "collector.code_token_open", "collector.code_token_bad", "GitLab"}
	case store.HostBitbucket:
		return codeTokenSource{BitbucketTokenEnv, o.BitbucketTokenPath, "collector.code_token_unreadable", "collector.code_token_open", "collector.code_token_bad", "Bitbucket"}
	}
	return codeTokenSource{GitHubTokenEnv, o.GitHubTokenPath, "collector.github_token_unreadable", "collector.github_token_open", "", "GitHub"}
}

// codeToken finds the token of one code host: environment → 0600 file → the host's CLI login.
// "" with a nil error = no token anywhere; an error = a token was set but cannot be used.
func (o Options) codeToken(ctx context.Context, kind, host string) (string, error) {
	src := o.codeTokenSource(kind)
	if v := strings.TrimSpace(o.getenv(src.env)); v != "" {
		return v, src.valid(v)
	}
	if src.file != "" {
		v, found, err := readSecretFile(src.file, src.unreadKey, src.openKey)
		if err == nil && found {
			err = src.valid(v)
		}
		if found || err != nil {
			return v, err
		}
	}
	return o.cliToken(ctx, kind, host), nil
}

// valid: validToken with the message of that host's token.
func (src codeTokenSource) valid(v string) error {
	if err := validToken(v); err != nil && src.badKey != "" {
		return errors.New(i18n.T(src.badKey, src.label))
	} else if err != nil {
		return err
	}
	return nil
}

// cliToken asks the host's CLI for its stored token; "" when there is no CLI, no login or not exactly one valid line.
func (o Options) cliToken(ctx context.Context, kind, host string) string {
	name, args := cliTokenCommand(kind, host)
	if name == "" || o.RunCLI == nil {
		return ""
	}
	out, err := o.RunCLI(ctx, name, args...)
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(out))
	if strings.Contains(v, "\n") || validToken(v) != nil {
		return ""
	}
	return v
}

// readSecretFile reads a one-line token file that only the owner may read (0600).
// found is false when the file does not exist.
func readSecretFile(path, unreadKey, openKey string) (string, bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", true, errors.New(i18n.T(unreadKey, path))
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", true, errors.New(i18n.T(openKey, path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", true, errors.New(i18n.T(unreadKey, path))
	}
	return strings.TrimSpace(string(raw)), true, nil
}

// anyCodeToken: a GitLab or Bitbucket token is set (environment, file or a glab login for gitlab.com) —
// enough for a run without any other token to ask chiron for the code host targets.
func (o Options) anyCodeToken() bool {
	for _, kind := range []string{store.HostGitLab, store.HostBitbucket} {
		if v, err := o.codeToken(context.Background(), kind, ""); v != "" || err != nil {
			return true
		}
	}
	return false
}
