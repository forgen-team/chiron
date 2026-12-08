// Package pseudo pseudonymizes text before it is sent to an external model.
// It is the blocking stage of every outbound call: Pseudonymize
// returns an error whenever the result must not be sent, and callers must not
// send on error (fail closed). Everything here is pure — no DB, HTTP or LLM.
//
// Flow: Pseudonymize (dictionary + auto removal) → Check/Gate (3
// leak check, run again inside Pseudonymize) → send → Restore.
package pseudo

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Kind mirrors pseudonym_entries.kind. The owner's own name
// (⟦ME⟧) is a KindPerson entry without a MemberID.
type Kind string

const (
	KindPerson   Kind = "person"
	KindOrg      Kind = "org"
	KindTeam     Kind = "team"
	KindProject  Kind = "project"
	KindCustomer Kind = "customer"
	KindPlace    Kind = "place"
	KindOther    Kind = "other"
)

// Entry is one row of pseudonym_entries: a real surface form and its token.
// Several surfaces of one person ("김지은", "지은", "Jieun", "JE") share a token.
type Entry struct {
	Kind     Kind
	MemberID string // empty for non-member entries
	Surface  string // real spelling as written in records
	Token    string // e.g. "⟦P3⟧", "⟦ORG1⟧", "⟦ME⟧"
	// Display is what Restore writes back for Token (members.display_name for
	// people). [추정] When empty, the token's first listed surface is used —
	// registration lists display_name first, and "longest" would pick "Minsu"
	// over "김민수".
	Display string
	// Directory: made automatically from a people directory (슬랙에서 자동, 설계 결정 19).
	// Inputs are pseudonymized with it, but the final outbound check leaves it
	// out (WithoutDirectory): chiron's own prompt words ("하나", "made") may
	// share a spelling, and those names were never checked there before.
	Directory bool
}

// WithoutDirectory is the dictionary without the directory entries — for the
// final leak check of the whole outbound text.
func (d Dict) WithoutDirectory() Dict {
	out := Dict{Exceptions: d.Exceptions, Entries: make([]Entry, 0, len(d.Entries))}
	for _, e := range d.Entries {
		if !e.Directory {
			out.Entries = append(out.Entries, e)
		}
	}
	return out
}

// Dict is the substitution dictionary plus the "이름이 아니에요" exception list:
// words the owner confirmed are not names, so they never hold a send.
type Dict struct {
	Entries    []Entry
	Exceptions []string
}

// Result is the pseudonymized text, the table to restore the reply with, and
// the leak-check findings (stored as ai_calls.leak_check).
type Result struct {
	Text     string    `json:"text"`
	Table    Table     `json:"table"`
	Findings []Finding `json:"findings"`
}

var (
	// ErrInvalidDict: the dictionary itself is unusable; nothing may be sent.
	ErrInvalidDict = errors.New("pseudo: invalid dictionary")
	// ErrLeak: a dictionary surface or auto-removal pattern is still present
	// after pseudonymization — 전송 중단.
	ErrLeak = errors.New("pseudo: identifier left in outbound text")
	// ErrHold: name candidates outside the dictionary were found —
	// 전송 보류 until the owner registers them or marks them as not a name.
	ErrHold = errors.New("pseudo: unregistered name candidates")
)

// tokenRe matches well-formed tokens; text inside them is never rewritten.
var tokenRe = regexp.MustCompile(`⟦[A-Z]+[0-9]*⟧`)

// autoTokens are emitted auto removal and are never restored.
var autoTokens = map[string]bool{
	"⟦EMAIL⟧": true, "⟦PHONE⟧": true, "⟦URL⟧": true,
	"⟦HANDLE⟧": true, "⟦ID⟧": true, "⟦TICKET⟧": true,
}

// ValidateEntry reports why an entry cannot be used, so registration can
// reject it early instead of every later send failing.
func ValidateEntry(e Entry) error {
	surface := strings.TrimSpace(e.Surface)
	if surface == "" {
		return fmt.Errorf("%w: empty surface for %s", ErrInvalidDict, e.Token)
	}
	if strings.ContainsAny(surface, "⟦⟧") {
		return fmt.Errorf("%w: surface %q contains token brackets", ErrInvalidDict, surface)
	}
	// [추정] 한 글자 표기("J", "훈")는 거의 모든 글에서 오탐을 내서 막는다. 이니셜은 2자 이상("JE").
	if len(normalize([]rune(surface)).folded) < 2 || runeCountNoSep(surface) < 2 {
		return fmt.Errorf("%w: surface %q is shorter than 2 characters", ErrInvalidDict, surface)
	}
	if !tokenRe.MatchString(e.Token) || tokenRe.FindString(e.Token) != e.Token {
		return fmt.Errorf("%w: token %q is not of the form ⟦ABC1⟧", ErrInvalidDict, e.Token)
	}
	if autoTokens[e.Token] {
		return fmt.Errorf("%w: token %q is reserved for auto removal", ErrInvalidDict, e.Token)
	}
	return nil
}

// Pseudonymize replaces dictionary surfaces with tokens and auto-removes
// contact data, then runs the leak check on the result. A non-nil error means
// the text must not be sent; Result.Findings explains why (for the 보류 UI).
func Pseudonymize(text string, d Dict) (Result, error) {
	m, err := newMatcher(d.Entries)
	if err != nil {
		return Result{}, err
	}
	out := removePatterns(prepare(text))
	used := map[string]bool{}
	var joins []Finding
	ctx := []rune(out)
	out = mapPlain(out, func(seg string) string {
		replaced, j := m.replace(seg, ctx, used)
		joins = append(joins, j...)
		return replaced
	})
	res := Result{Text: out, Table: buildTable(d.Entries, used)}
	res.Findings = append(joins, check(out, m, d.Exceptions)...)
	return res, Gate(res.Findings)
}

// buildTable maps each token used in this text to its display name. Tokens the
// text did not contain are left out on purpose: if the reply carries one, the
// model made it up and Restore flags it.
func buildTable(entries []Entry, used map[string]bool) Table {
	t := Table{}
	explicit := map[string]bool{}
	for _, e := range entries {
		if !used[e.Token] || explicit[e.Token] {
			continue
		}
		if e.Display != "" {
			t[e.Token], explicit[e.Token] = e.Display, true
			continue
		}
		if _, ok := t[e.Token]; !ok {
			t[e.Token] = e.Surface
		}
	}
	return t
}

// mapPlain applies f to the text between well-formed tokens, so tokens are
// never rewritten and every segment starts and ends at a word boundary.
func mapPlain(text string, f func(string) string) string {
	locs := tokenRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return f(text)
	}
	var b strings.Builder
	last := 0
	for _, l := range locs {
		b.WriteString(f(text[last:l[0]]))
		b.WriteString(text[l[0]:l[1]])
		last = l[1]
	}
	b.WriteString(f(text[last:]))
	return b.String()
}

// eachPlain calls f for every segment between well-formed tokens.
func eachPlain(text string, f func(string)) {
	mapPlain(text, func(seg string) string { f(seg); return seg })
}
