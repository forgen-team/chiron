package i18n

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The web shows API errors (key + params), field labels (label.*) and the
// /v1/status texts (status.*) from its own dictionary, in the screen language.
// Those three files are made from the catalogs here, with the param names of
// docs/API-ERRORS.md, so the web and the server never drift:
//
//	CHIRON_UPDATE_WEB_DICT=1 go test ./internal/i18n -run TestWebDict
var webDictDir = filepath.Join("..", "..", "web", "src", "shared", "i18n", "dict")

// docRow is one row of a docs/API-ERRORS.md table: | `key` | … | meaning |.
var docRow = regexp.MustCompile("^\\| `([a-z][a-z0-9_.]*)` \\|(?:.*\\|)? (.*) \\|$")

var docParam = regexp.MustCompile(`\{(\w+)\}`)

// paramNames reads the named params of each key from docs/API-ERRORS.md, in order.
func paramNames(t *testing.T) map[string][]string {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "API-ERRORS.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, line := range strings.Split(string(b), "\n") {
		m := docRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		if _, seen := out[m[1]]; seen {
			continue
		}
		names := []string{}
		for _, p := range docParam.FindAllStringSubmatch(m[2], -1) {
			names = append(names, p[1])
		}
		out[m[1]] = names
	}
	return out
}

// webTemplate turns a catalog template into the web form: each %s becomes
// {name} in order, %% becomes %.
func webTemplate(tmpl string, names []string) (string, error) {
	var b strings.Builder
	n := 0
	for i := 0; i < len(tmpl); i++ {
		if tmpl[i] != '%' || i+1 == len(tmpl) {
			b.WriteByte(tmpl[i])
			continue
		}
		switch tmpl[i+1] {
		case '%':
			b.WriteByte('%')
		case 's':
			if n >= len(names) {
				return "", fmt.Errorf("%d %%s but the doc names %v", n+1, names)
			}
			b.WriteString("{" + names[n] + "}")
			n++
		default:
			return "", fmt.Errorf("verb %%%c (API messages use %%s only)", tmpl[i+1])
		}
		i++
	}
	if n != len(names) {
		return "", fmt.Errorf("%d %%s but the doc names %v", n, names)
	}
	return b.String(), nil
}

// webFiles are the three dictionary files: file → (web key of a catalog key, or "" when not in that file).
var webFiles = []struct {
	file  string
	area  string
	webOf func(key string) string
}{
	{"errors.ts", "errors", func(k string) string {
		if strings.HasPrefix(k, "label.") || strings.HasPrefix(k, "status.") {
			return ""
		}
		return "errors." + k
	}},
	{"label.ts", "label", func(k string) string {
		if strings.HasPrefix(k, "label.") {
			return k
		}
		return ""
	}},
	{"status.ts", "status", func(k string) string {
		if strings.HasPrefix(k, "status.") {
			return k
		}
		return ""
	}},
}

func jsString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func webDictFile(t *testing.T, names map[string][]string, area string, webOf func(string) string) string {
	keys := []string{}
	for k := range en {
		if isAPIKey(k) && webOf(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("// Made from internal/i18n (messages_en.go, messages_ko.go) and the param names in docs/API-ERRORS.md —\n")
	b.WriteString("// do not edit by hand: change the catalogs, then run\n")
	b.WriteString("//   CHIRON_UPDATE_WEB_DICT=1 go test ./internal/i18n -run TestWebDict\n")
	b.WriteString("import { defineDict } from \"../define\";\n\n")
	b.WriteString("export const " + area + " = defineDict({\n")
	for _, lang := range []string{EN, KO} {
		b.WriteString("  " + lang + ": {\n")
		for _, k := range keys {
			text, err := webTemplate(catalog(lang)[k], names[k])
			if err != nil {
				t.Errorf("%s (%s): %v", k, lang, err)
			}
			b.WriteString("    " + jsString(webOf(k)) + ": " + jsString(text) + ",\n")
		}
		b.WriteString("  },\n")
	}
	b.WriteString("});\n")
	return b.String()
}

// TestWebDict: the web dictionaries of API errors, labels and status texts
// have exactly the API keys of the catalogs, with the same texts and params.
func TestWebDict(t *testing.T) {
	names := paramNames(t)
	update := os.Getenv("CHIRON_UPDATE_WEB_DICT") != ""
	for _, f := range webFiles {
		want := webDictFile(t, names, f.area, f.webOf)
		path := filepath.Join(webDictDir, f.file)
		if update {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s is not up to date with the catalogs — run CHIRON_UPDATE_WEB_DICT=1 go test ./internal/i18n -run TestWebDict", path)
		}
	}
}

func TestWebTemplate(t *testing.T) {
	if got, err := webTemplate("At most %s of %s (100%%)", []string{"max", "n"}); err != nil || got != "At most {max} of {n} (100%)" {
		t.Errorf("webTemplate = %q, %v", got, err)
	}
	if _, err := webTemplate("At most %s", nil); err == nil {
		t.Error("a verb without a doc name must fail")
	}
	if _, err := webTemplate("%d left", []string{"n"}); err == nil {
		t.Error("a verb other than s must fail")
	}
}
