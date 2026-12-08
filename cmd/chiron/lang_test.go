package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/config"
	"github.com/forgen-team/chiron/internal/i18n"
)

// --help is English by default and Korean with CHIRON_LANG=ko (the Korean setting).
func TestHelpLanguage(t *testing.T) {
	for lang, want := range map[string][]string{
		"":   {"print the version and exit", "do not open the browser at start", "try it with an example team"},
		"ko": {"버전을 출력하고 종료", "시작할 때 브라우저를 열지 않음", "예시 팀으로 둘러보기", "chiron collect slack", "chiron help"},
	} {
		t.Setenv(i18n.EnvLang, lang)
		var out bytes.Buffer
		if _, _, err := parseArgs([]string{"--help"}, config.Config{}, &out); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("--help: %v", err)
		}
		// `chiron help` is the same help and a normal exit (flag.ErrHelp ends main with code 0).
		var helpOut bytes.Buffer
		if _, _, err := parseArgs([]string{"help"}, config.Config{}, &helpOut); !errors.Is(err, flag.ErrHelp) || helpOut.String() != out.String() {
			t.Fatalf("help: %v\n%s", err, helpOut.String())
		}
		for _, w := range want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("CHIRON_LANG=%q: help lacks %q:\n%s", lang, w, out.String())
			}
		}
	}
	t.Setenv(i18n.EnvLang, "")
	var out bytes.Buffer
	if _, _, err := parseArgs([]string{"--demo", "--data-dir", t.TempDir()}, config.Config{}, &out); err == nil ||
		!strings.Contains(out.String(), "--demo cannot be used with --data-dir or the Witems mode") {
		t.Fatalf("demo conflict: %v %q", err, out.String())
	}
}
