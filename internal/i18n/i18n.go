// Package i18n holds the user-facing text of the CLI and the API errors in
// two catalogs: English (the default) and Korean (CHIRON_LANG=ko, or a ko
// locale in LC_ALL / LC_MESSAGES / LANG when CHIRON_LANG is unset).
// It has no outside dependencies; text is plain fmt templates.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

// EnvLang names the environment variable that picks the language.
const EnvLang = "CHIRON_LANG"

// Supported languages.
const (
	EN = "en"
	KO = "ko"
)

// Lang is the language for this process: LangFrom(os.Getenv). It reads the
// environment on every call, so tests can change it with t.Setenv.
func Lang() string { return LangFrom(os.Getenv) }

// localeVars are the standard locale variables, in POSIX precedence.
var localeVars = []string{"LC_ALL", "LC_MESSAGES", "LANG"}

// LangFrom picks the language: CHIRON_LANG when set, else the first non-empty
// of LC_ALL → LC_MESSAGES → LANG, else English. The chosen value is ko when
// it starts with "ko" (ko, ko-KR, ko_KR.UTF-8…) and en otherwise, so
// CHIRON_LANG=en on a Korean Mac still gives English.
func LangFrom(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv(EnvLang)); v != "" {
		return pick(v)
	}
	for _, key := range localeVars {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return pick(v)
		}
	}
	return EN
}

func pick(v string) string {
	if strings.HasPrefix(strings.ToLower(v), KO) {
		return KO
	}
	return EN
}

func catalog(lang string) map[string]string {
	if lang == KO {
		return ko
	}
	return en
}

// T is the text of key in Lang(), filled with args like fmt.Sprintf. A key
// missing in Korean falls back to English; a key missing in both shows the
// key itself (TestCatalogsMatch keeps both complete).
func T(key string, args ...any) string {
	return TIn(Lang(), key, args...)
}

// TIn is T in a given language.
func TIn(lang, key string, args ...any) string {
	tmpl, ok := catalog(lang)[key]
	if !ok {
		tmpl, ok = en[key]
	}
	if !ok {
		if len(args) == 0 {
			return key
		}
		return key + fmt.Sprint(args...)
	}
	if len(args) == 0 {
		return strings.ReplaceAll(tmpl, "%%", "%")
	}
	return fmt.Sprintf(tmpl, args...)
}

// Param is one named value of a Msg. The params fill the template's verbs in
// order, so a template for a Msg uses %s only.
type Param struct {
	Name  string
	Value string
	label *Msg
}

// P is a param shown as is.
func P(name string, value any) Param { return Param{Name: name, Value: fmt.Sprint(value)} }

// L is a param that is itself a message (a field label): the text shows the
// label's text, and Params reports the label's key.
func L(name string, label Msg) Param { return Param{Name: name, Value: label.Key, label: &label} }

// Msg is a stable message key with named params — what an API error carries
// so a client can show it in its own language.
type Msg struct {
	Key    string
	Params []Param
}

// M builds a Msg.
func M(key string, params ...Param) Msg { return Msg{Key: key, Params: params} }

// Text is the message in Lang().
func (m Msg) Text() string {
	if m.Key == DayKey && len(m.Params) == 1 {
		return DayText(Lang(), m.Params[0].Value)
	}
	args := make([]any, len(m.Params))
	for i, p := range m.Params {
		if p.label != nil {
			args[i] = p.label.Text()
		} else {
			args[i] = p.Value
		}
	}
	return T(m.Key, args...)
}

// ParamMap is the params by name (a label adds its own params too), nil when
// there are none.
func (m Msg) ParamMap() map[string]string {
	if len(m.Params) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, p := range m.Params {
		out[p.Name] = p.Value
		if p.label != nil {
			for k, v := range p.label.ParamMap() {
				out[k] = v
			}
		}
	}
	return out
}

// Error is an error whose text is a Msg, rendered when Error is called.
type Error struct{ Msg Msg }

// E builds an *Error.
func E(key string, params ...Param) *Error { return &Error{Msg: M(key, params...)} }

func (e *Error) Error() string { return e.Msg.Text() }

// Plural picks the key for a count: one when n is 1, other otherwise. English
// needs both; the Korean catalog gives the two keys the same text.
func Plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
}

// N is a count with its noun in Lang(): the template key+"_one" when n is 1
// (English singular), key otherwise — "1 message", "2 messages". A line with
// several counts fills one N per count, so each noun follows its own number.
func N(key string, n int) string {
	return T(Plural(n, key+"_one", key), n)
}
