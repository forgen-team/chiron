package collector

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// AgentLabel is the launchd job of the collector (runs once an hour).
const AgentLabel = "io.github.forgen-team.chiron.collect"

// CheckAgentLabel is the launchd job of the short check (`--check`, every
// checkInterval): it asks chiron for a '지금 가져오기' request only.
const CheckAgentLabel = "io.github.forgen-team.chiron.collect.check"

// agentInterval is the launchd StartInterval in seconds [제안값: 1시간; 팀원별 주기는 서버 설정].
const agentInterval = 3600

// checkInterval is the short check's StartInterval [제안값: 5분, slackpull.CheckInterval].
const checkInterval = 300

func agentPath(home string) string { return labelPath(home, AgentLabel) }

func checkAgentPath(home string) string { return labelPath(home, CheckAgentLabel) }

func labelPath(home, label string) string {
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// agentEnv is the environment the jobs get. launchd does not pass the shell's
// (no LANG either), so the language is decided at install time with the same
// rule as the CLI (CHIRON_LANG > LC_ALL > LC_MESSAGES > LANG > en) and written
// into the plist as CHIRON_LANG. Never a token.
func agentEnv(getenv func(string) string) map[string]string {
	return map[string]string{i18n.EnvLang: i18n.LangFrom(getenv)}
}

// agentPlist runs `<exe> collect slack [--config …] [--slack-token-file …]` every
// hour; output goes to logPath (one line per run, no token, no message text).
func agentPlist(exe string, extra []string, env map[string]string, logPath string) string {
	return plist(AgentLabel, append([]string{exe, "collect", "slack"}, extra...), env, agentInterval, logPath)
}

// checkPlist runs `<exe> collect slack --check [--config …] [--slack-token-file …]` every checkInterval.
func checkPlist(exe string, extra []string, env map[string]string, logPath string) string {
	return plist(CheckAgentLabel, append([]string{exe, "collect", "slack", "--check"}, extra...), env, checkInterval, logPath)
}

func plist(label string, argv []string, env map[string]string, interval int, logPath string) string {
	var args bytes.Buffer
	for _, a := range argv {
		fmt.Fprintf(&args, "\n\t\t<string>%s</string>", xmlText(a))
	}
	var envXML bytes.Buffer
	if len(env) > 0 {
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		envXML.WriteString("\n\t<key>EnvironmentVariables</key>\n\t<dict>")
		for _, k := range keys {
			fmt.Fprintf(&envXML, "\n\t\t<key>%s</key>\n\t\t<string>%s</string>", xmlText(k), xmlText(env[k]))
		}
		envXML.WriteString("\n\t</dict>")
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>%s
	</array>%s
	<key>StartInterval</key>
	<integer>%d</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, label, args.String(), envXML.String(), interval, xmlText(logPath), xmlText(logPath))
}

// launchctl runs launchctl (replaced in tests).
var launchctl = func(args ...string) error {
	out, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %v %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// installAgent installs the hourly job and the short check job.
func installAgent(home, exe string, extra []string, env map[string]string, logPath string) (string, error) {
	path := agentPath(home)
	if err := load(path, AgentLabel, agentPlist(exe, extra, env, logPath)); err != nil {
		return path, err
	}
	return path, load(checkAgentPath(home), CheckAgentLabel, checkPlist(exe, extra, env, logPath))
}

func load(path, label, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	_ = launchctl("bootout", domain()+"/"+label) // not loaded yet is fine
	return launchctl("bootstrap", domain(), path)
}

func uninstallAgent(home string) (string, error) {
	for _, label := range []string{CheckAgentLabel, AgentLabel} {
		_ = launchctl("bootout", domain()+"/"+label)
		if err := os.Remove(labelPath(home, label)); err != nil && !os.IsNotExist(err) {
			return labelPath(home, label), err
		}
	}
	return agentPath(home), nil
}

// KickCheck runs the short check job now (standalone chiron on the same Mac,
// after a '지금 가져오기' request). Without -k: a check already running is
// left alone (its follow-up ask picks the request up). Not installed = error.
func KickCheck() error {
	return launchctl("kickstart", domain()+"/"+CheckAgentLabel)
}

// checkAgentState is what an hourly run tells chiron about the 5-minute check job (macOS only):
// ok = its plist is in ~/Library/LaunchAgents and launchd has it loaded, missing = either is not so
// (a collector installed before the check job existed). Other systems say nothing ("").
func (o Options) checkAgentState() string {
	if o.GOOS != "darwin" || o.Home == "" {
		return ""
	}
	if _, err := os.Stat(checkAgentPath(o.Home)); err != nil {
		return store.CheckAgentMissing
	}
	if err := launchctl("print", domain()+"/"+CheckAgentLabel); err != nil {
		return store.CheckAgentMissing
	}
	return store.CheckAgentOK
}
