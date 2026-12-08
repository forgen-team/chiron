package i18n

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Every key is in both catalogs.
func TestCatalogsMatch(t *testing.T) {
	for k := range en {
		if _, ok := ko[k]; !ok {
			t.Errorf("%s: in English, missing in Korean", k)
		}
	}
	for k := range ko {
		if _, ok := en[k]; !ok {
			t.Errorf("%s: in Korean, missing in English", k)
		}
	}
	for k, v := range en {
		if strings.TrimSpace(v) == "" || strings.TrimSpace(ko[k]) == "" {
			t.Errorf("%s: empty text", k)
		}
	}
}

var verb = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[a-zA-Z%]`)

func verbs(s string) []string {
	out := []string{}
	for _, v := range verb.FindAllString(s, -1) {
		if v != "%%" {
			out = append(out, v)
		}
	}
	return out
}

// The placeholders (%s, %d…) are the same, in the same order, in both catalogs.
func TestPlaceholdersMatch(t *testing.T) {
	for k, e := range en {
		if a, b := verbs(e), verbs(ko[k]); !reflect.DeepEqual(a, b) {
			t.Errorf("%s: English %v, Korean %v", k, a, b)
		}
	}
	if got := verbs("a %s b %d c %% d %.1f %[2]s"); !reflect.DeepEqual(got, []string{"%s", "%d", "%.1f", "%[2]s"}) {
		t.Errorf("verbs() = %v", got)
	}
}

func TestLang(t *testing.T) {
	for _, k := range localeVars {
		t.Setenv(k, "")
	}
	for v, want := range map[string]string{"": EN, "en": EN, "ko": KO, "ko-KR": KO, "KO_kr.UTF-8": KO, "ja": EN, " ko ": KO} {
		t.Setenv(EnvLang, v)
		if got := Lang(); got != want {
			t.Errorf("CHIRON_LANG=%q: Lang() = %s, want %s", v, got, want)
		}
	}
}

// CHIRON_LANG > LC_ALL > LC_MESSAGES > LANG > en; the first non-empty one decides.
func TestLangFromLocale(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"nothing set", map[string]string{}, EN},
		{"LANG ko", map[string]string{"LANG": "ko_KR.UTF-8"}, KO},
		{"LANG en", map[string]string{"LANG": "en_US.UTF-8"}, EN},
		{"LANG C", map[string]string{"LANG": "C"}, EN},
		{"LC_MESSAGES over LANG", map[string]string{"LC_MESSAGES": "ko_KR.UTF-8", "LANG": "en_US.UTF-8"}, KO},
		{"LC_MESSAGES en over LANG ko", map[string]string{"LC_MESSAGES": "en_US.UTF-8", "LANG": "ko_KR.UTF-8"}, EN},
		{"LC_ALL over LC_MESSAGES", map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "ko_KR.UTF-8", "LANG": "ko_KR.UTF-8"}, EN},
		{"LC_ALL ko", map[string]string{"LC_ALL": "ko_KR.UTF-8", "LANG": "en_US.UTF-8"}, KO},
		{"empty LC_ALL is skipped", map[string]string{"LC_ALL": " ", "LANG": "ko_KR.UTF-8"}, KO},
		{"CHIRON_LANG en over a Korean locale", map[string]string{EnvLang: "en", "LC_ALL": "ko_KR.UTF-8", "LANG": "ko_KR.UTF-8"}, EN},
		{"CHIRON_LANG ko over an English locale", map[string]string{EnvLang: "ko", "LC_ALL": "en_US.UTF-8"}, KO},
	}
	for _, c := range cases {
		getenv := func(k string) string { return c.env[k] }
		if got := LangFrom(getenv); got != c.want {
			t.Errorf("%s: LangFrom = %s, want %s", c.name, got, c.want)
		}
	}
	// Lang() reads the real environment with the same rule.
	t.Setenv(EnvLang, "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "ko_KR.UTF-8")
	if got := Lang(); got != KO {
		t.Errorf("LANG=ko_KR.UTF-8: Lang() = %s, want ko", got)
	}
}

func TestTAndMsg(t *testing.T) {
	en["test.hello"], ko["test.hello"] = "Hello %s, %v left (100%%)", "%s 님, %v개 남음 (100%%)"
	en["test.label"], ko["test.label"] = "task %s title", "%s번째 일 제목"
	en["test.plain"], ko["test.plain"] = "100%% done", "100%% 끝"
	t.Cleanup(func() {
		for _, k := range []string{"test.hello", "test.label", "test.plain"} {
			delete(en, k)
			delete(ko, k)
		}
	})
	t.Setenv(EnvLang, "")
	if got := T("test.hello", "Ann", 3); got != "Hello Ann, 3 left (100%)" {
		t.Errorf("en T = %q", got)
	}
	if got := T("test.plain"); got != "100% done" {
		t.Errorf("no-arg T = %q", got)
	}
	if got := T("no.such.key"); got != "no.such.key" {
		t.Errorf("missing key = %q", got)
	}
	m := M("test.hello", L("field", M("test.label", P("n", 2))), P("left", 3))
	if got := m.Text(); got != "Hello task 2 title, 3 left (100%)" {
		t.Errorf("en Msg = %q", got)
	}
	if got := m.ParamMap(); !reflect.DeepEqual(got, map[string]string{"field": "test.label", "n": "2", "left": "3"}) {
		t.Errorf("ParamMap = %v", got)
	}
	if M("test.plain").ParamMap() != nil {
		t.Error("ParamMap without params should be nil")
	}
	t.Setenv(EnvLang, "ko")
	if got := m.Text(); got != "2번째 일 제목 님, 3개 남음 (100%)" {
		t.Errorf("ko Msg = %q", got)
	}
	if err := E("test.plain"); err.Error() != "100% 끝" {
		t.Errorf("ko Error = %q", err.Error())
	}
}

// keyLit is a string literal shaped like a message key ("member.not_found").
var keyLit = regexp.MustCompile(`"([a-z][a-z0-9_]*)\.([a-z0-9_.]+)"`)

// notKeys are literals of that shape that are not message keys (file names, a host, a scope).
var notKeys = map[string]bool{`"collector.json"`: true, `"collector.log"`: true, `"slack.com"`: true, `"ai.claude"`: true}

// Every key the code uses is in the catalog (a typo would show the bare key):
// any string literal "<section>.<name>" whose section is a catalog section.
func TestKeysUsedExist(t *testing.T) {
	root := filepath.Join("..", "..")
	sections := map[string]bool{}
	for k := range en {
		sections[strings.SplitN(k, ".", 2)[0]] = true
	}
	var missing []string
	used := map[string]bool{}
	seen := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range keyLit.FindAllStringSubmatch(string(b), -1) {
				if !sections[m[1]] || notKeys[m[0]] {
					continue
				}
				seen++
				used[m[1]+"."+m[2]] = true
				if key := m[1] + "." + m[2]; en[key] == "" {
					missing = append(missing, path+": "+key)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("key not in the catalog: %s", m)
	}
	for k := range en {
		if !used[k] && !strings.HasPrefix(k, "test.") {
			t.Errorf("key in the catalog but not used: %s", k)
		}
	}
	if seen < len(en)/2 {
		t.Errorf("found only %d key uses for %d keys — is the pattern still right?", seen, len(en))
	}
}

// nonAPISections are not API messages: the CLI (cli, collector) and the
// screen text the server builds (screen: today cards, export files, allocation
// notes…). They take typed fmt args and are not in docs/API-ERRORS.md.
var nonAPISections = map[string]bool{"cli": true, "collector": true, "screen": true, "test": true}

func isAPIKey(k string) bool { return !nonAPISections[strings.SplitN(k, ".", 2)[0]] }

// API messages are filled from string params (Msg), so their templates use %s
// only; the other sections take typed fmt args.
func TestAPITemplatesUseStringVerbs(t *testing.T) {
	for k, e := range en {
		if !isAPIKey(k) {
			continue
		}
		for _, v := range verbs(e) {
			if v != "%s" {
				t.Errorf("%s: %s in an API message (use %%s)", k, v)
			}
		}
	}
}

// docs/API-ERRORS.md lists every API key (all but the CLI sections).
func TestAPIKeysDocumented(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "API-ERRORS.md"))
	if err != nil {
		t.Fatal(err)
	}
	for k := range en {
		if !isAPIKey(k) {
			continue
		}
		if !strings.Contains(string(b), "| `"+k+"` |") {
			t.Errorf("%s is not in docs/API-ERRORS.md", k)
		}
	}
}
