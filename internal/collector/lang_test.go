package collector

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// The collector tests compare the Korean text (CHIRON_LANG=ko, the Korean
// setting); TestEnglishByDefault checks the default language.
func TestMain(m *testing.M) {
	os.Setenv(i18n.EnvLang, "ko")
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		os.Setenv(k, "") // the developer's own locale must not change the tests
	}
	os.Exit(m.Run())
}

func TestEnglishByDefault(t *testing.T) {
	t.Setenv(i18n.EnvLang, "")
	var out, errOut bytes.Buffer
	if code := run(Options{}, nil, nil, &out, &errOut); code != 2 || !strings.HasPrefix(errOut.String(), "Usage: chiron collect slack [--setup") ||
		!strings.Contains(errOut.String(), "--install-agent          Install 2 launchd jobs") {
		t.Fatalf("exit %d usage:\n%s", code, errOut.String())
	}
	e := newEnv(t, "", "https://witems.example.com/apps-api/chiron")
	e.o.ConfigPath += ".missing"
	code, _, stderr := e.run(t)
	if code != 1 || !strings.Contains(stderr, "No collector settings yet. Run `chiron collect slack --setup` first") {
		t.Fatalf("exit %d %q", code, stderr)
	}
	t.Setenv(i18n.EnvLang, "ko-KR")
	errOut.Reset()
	if run(Options{}, nil, nil, &out, &errOut); !strings.HasPrefix(errOut.String(), "쓰는 법: chiron collect slack") {
		t.Fatalf("ko usage:\n%s", errOut.String())
	}
}

// --install-agent decides the language once, with the CLI's rule
// (CHIRON_LANG > LC_ALL > LC_MESSAGES > LANG > en), and writes it into both
// plists as CHIRON_LANG: launchd does not pass the shell's environment.
func TestAgentPassesLang(t *testing.T) {
	old := launchctl
	launchctl = func(...string) error { return nil }
	t.Cleanup(func() { launchctl = old })
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"CHIRON_LANG ko", map[string]string{i18n.EnvLang: "ko"}, "ko"},
		{"nothing set", map[string]string{}, "en"},
		{"Korean Mac (LANG only)", map[string]string{"LANG": "ko_KR.UTF-8"}, "ko"},
		{"LC_ALL over LANG", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "ko_KR.UTF-8"}, "en"},
		{"CHIRON_LANG en over a Korean locale", map[string]string{i18n.EnvLang: "en", "LANG": "ko_KR.UTF-8"}, "en"},
	}
	for _, c := range cases {
		e := newEnv(t, "", "https://witems.example.com/apps-api/chiron")
		e.o.Getenv = func(k string) string { return c.env[k] }
		if code, _, errOut := e.run(t, "--install-agent"); code != 0 {
			t.Fatalf("%s: install: %s", c.name, errOut)
		}
		want := "<key>EnvironmentVariables</key>\n\t<dict>\n\t\t<key>CHIRON_LANG</key>\n\t\t<string>" + c.want + "</string>\n\t</dict>"
		for _, p := range []string{agentPath(e.o.Home), checkAgentPath(e.o.Home)} {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), want) {
				t.Errorf("%s: plist %s has no CHIRON_LANG=%s:\n%s", c.name, p, c.want, b)
			}
		}
	}
}
