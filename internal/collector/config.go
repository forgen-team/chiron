package collector

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/forgen-team/chiron/internal/config"
	"github.com/forgen-team/chiron/internal/i18n"
)

// Config is collector.json (0600): where to upload and the collector token.
type Config struct {
	Target string `json:"target"`
	Token  string `json:"token"`
}

const collectorTokenPrefix = "chc_"

// LoadConfig reads collector.json.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, errors.New(i18n.T("collector.config_missing"))
	}
	if err != nil {
		return Config{}, errors.New(i18n.T("collector.config_unreadable", path))
	}
	var c Config
	if json.Unmarshal(raw, &c) != nil || c.Target == "" || !strings.HasPrefix(c.Token, collectorTokenPrefix) {
		return Config{}, errors.New(i18n.T("collector.config_bad", path))
	}
	return c, nil
}

// SaveConfig writes collector.json with 0600 in a 0700 folder — also when the
// folder or an older file had looser permissions (보안 검토 L4). The new file
// is a fresh 0600 temp file (O_EXCL) renamed over the old one.
func SaveConfig(path string, c Config) error { return savePrivateJSON(path, c) }

// savePrivateJSON writes v as JSON with 0600 in a 0700 folder (collector.json, the calendar token).
func savePrivateJSON(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp, 0o600)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// LocalTarget is the standalone app's address on this Mac for the --setup hint:
// the port of CHIRON_PORT (the same variable the app reads), else config.DefaultPort.
// A server started with --port only is not visible here — the hint also points to
// the setup guide on the Slack import screen, which shows the address it is served on.
func LocalTarget(getenv func(string) string) string {
	port := config.DefaultPort
	if n, err := strconv.Atoi(strings.TrimSpace(getenv("CHIRON_PORT"))); err == nil && n > 0 && n < 65536 {
		port = n
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// setup asks for the target URL and the collector token (pasted by a person).
// local is the standalone address shown in the hint (LocalTarget).
func setup(path, local string, in io.Reader, out io.Writer) error {
	r := bufio.NewReader(in)
	fmt.Fprintln(out, i18n.T("collector.setup_title"))
	fmt.Fprintln(out, i18n.T("collector.setup_address_hint", local))
	fmt.Fprint(out, i18n.T("collector.setup_address"))
	line, _ := r.ReadString('\n')
	target, err := ValidTarget(line)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, i18n.T("collector.setup_token_hint"))
	fmt.Fprint(out, i18n.T("collector.setup_token"))
	line, _ = r.ReadString('\n')
	token := strings.TrimSpace(line)
	if !strings.HasPrefix(token, collectorTokenPrefix) || len(token) > 200 || strings.ContainsAny(token, " \t") {
		return errors.New(i18n.T("collector.token_bad"))
	}
	if err := SaveConfig(path, Config{Target: target, Token: token}); err != nil {
		return errors.New(i18n.T("collector.config_save_failed", path))
	}
	fmt.Fprintln(out, i18n.T("collector.setup_saved", path))
	return nil
}

// slackTokenSource is where the Slack user token comes from, in order:
// --slack-token-file, CHIRON_SLACK_TOKEN, then (only with -tags slackmcp) the
// Slack MCP config. The token stays on this Mac — it is never sent to chiron
// or stored there (결정: 서버 DB 에 두지 않는다).
type slackTokenSource struct {
	file string // --slack-token-file
	slackMCPSource
}

// ErrNoSlackToken: no token file or environment variable was given (and, with
// -tags slackmcp, the Slack MCP config does not exist) — Slack is simply not
// set up on this Mac.
var ErrNoSlackToken error = i18n.E("collector.no_slack_token")

func (s slackTokenSource) read(env string) (string, error) {
	switch {
	case s.file != "":
		return readTokenFile(s.file)
	case strings.TrimSpace(env) != "":
		token, err := validSlackToken(env)
		if err != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("collector.env_slack_token"), err)
		}
		return token, nil
	}
	return s.fallback()
}

// readTokenFile reads a file that holds only the Slack user token. Like an
// ssh key, it must not be readable by group or others (보안: 토큰은 이 맥의 이
// 사용자만). The file is never written, copied or sent anywhere.
func readTokenFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.New(i18n.T("collector.slack_token_file_unreadable", path))
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", errors.New(i18n.T("collector.slack_token_file_open", path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New(i18n.T("collector.slack_token_file_unreadable", path))
	}
	token, err := validSlackToken(string(raw))
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("collector.slack_token_file", path), err)
	}
	return token, nil
}

// validSlackToken accepts one Slack token (xox…, no spaces inside). The
// token itself never goes into the error.
func validSlackToken(raw string) (string, error) {
	token := strings.TrimSpace(raw)
	if !strings.HasPrefix(token, "xox") || len(token) > 500 || strings.ContainsAny(token, " \t\r\n") {
		return "", errors.New(i18n.T("collector.slack_token_bad"))
	}
	return token, nil
}
