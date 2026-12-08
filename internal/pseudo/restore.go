package pseudo

import (
	"regexp"
	"strings"
)

// Table maps a token to the name written back into the reply ("⟦P3⟧" → "김지은").
type Table map[string]string

// IssueKind classifies a token Restore could not handle cleanly.
type IssueKind string

const (
	IssueUnknown  IssueKind = "unknown_token"  // well-formed but not in the table (모델이 지어낸 ⟦P9⟧) — left as is
	IssueBroken   IssueKind = "broken_token"   // a bracket is missing (⟦P3) — left as is
	IssueRepaired IssueKind = "repaired_token" // case/space/bracket variant restored (⟦ p3 ⟧ → 김지은)
)

// Issue marks a spot the UI should show as "확인 필요".
type Issue struct {
	Kind  IssueKind `json:"kind"`
	Text  string    `json:"text"`            // the token as it appeared in the reply (with context for broken ones)
	Token string    `json:"token,omitempty"` // canonical token, when one could be read
}

// Restored is the reply with tokens turned back into names.
type Restored struct {
	Text   string  `json:"text"`
	Issues []Issue `json:"issues"`
}

// tokenVariantRe matches a token written with either bracket pair, any case,
// spaces or full-width letters/digits inside.
// [추정] 양쪽 괄호가 다 있고 표에 있는 토큰으로 정확히 읽히는 변형은 뜻이 분명하므로
// 되돌리고 repaired 로 알린다. 한쪽 괄호가 없거나("⟦P3") 홑 대괄호("[P3]")는 되돌리지 않는다 —
// 앞의 것은 대로 확인 필요, 뒤의 것은 보통 글의 각주·목록 표시와 구별이 안 돼서.
var tokenVariantRe = regexp.MustCompile(`(⟦|【|〚|\[\[)[ \t\x{3000}]*([A-Za-zＡ-Ｚａ-ｚ]+)[ \t\x{3000}]*([0-9０-９]*)[ \t\x{3000}]*(⟧|】|〛|\]\])`)

// strayRe finds well-formed tokens (skipped) and lone brackets (broken).
var strayRe = regexp.MustCompile(`⟦[A-Z]+[0-9]*⟧|⟦|⟧`)

// Restore writes display names back for every token in t. Unknown and broken
// tokens are never guessed: they stay in the text and are reported. Auto
// removal tokens (⟦EMAIL⟧ …) are not restorable and are left silently.
func Restore(text string, t Table) Restored {
	var issues []Issue
	out := tokenVariantRe.ReplaceAllStringFunc(text, func(raw string) string {
		name, issue, ok := restoreOne(raw, t)
		if issue != nil {
			issues = append(issues, *issue)
		}
		if ok {
			return name
		}
		return raw
	})
	return Restored{Text: out, Issues: append(issues, strayBrackets(out)...)}
}

// restoreOne resolves one bracketed token match.
func restoreOne(raw string, t Table) (string, *Issue, bool) {
	sm := tokenVariantRe.FindStringSubmatch(raw)
	open, letters, digits, closing := sm[1], sm[2], sm[3], sm[4]
	token := "⟦" + strings.ToUpper(foldString(letters)) + foldString(digits) + "⟧"
	canonicalBrackets := open == "⟦" && closing == "⟧"
	if name, ok := t[token]; ok {
		if raw != token {
			return name, &Issue{Kind: IssueRepaired, Text: raw, Token: token}, true
		}
		return name, nil, true
	}
	if autoTokens[token] || !canonicalBrackets {
		return "", nil, false
	}
	return "", &Issue{Kind: IssueUnknown, Text: raw, Token: token}, false
}

// strayBrackets reports ⟦ or ⟧ that are not part of a well-formed token.
func strayBrackets(text string) []Issue {
	var out []Issue
	for _, loc := range strayRe.FindAllStringIndex(text, -1) {
		piece := text[loc[0]:loc[1]]
		if piece != "⟦" && piece != "⟧" {
			continue
		}
		out = append(out, Issue{Kind: IssueBroken, Text: snippet(text, loc[0], loc[1], piece == "⟦")})
	}
	return out
}

// snippet returns the bracket plus up to 6 runes on the side the token body
// would be, e.g. "⟦P3 와" or "기 P3⟧".
func snippet(text string, start, end int, forward bool) string {
	const span = 6
	if forward {
		rest := []rune(text[end:])
		return text[start:end] + string(rest[:min(span, len(rest))])
	}
	before := []rune(text[:start])
	return string(before[max(0, len(before)-span):]) + text[start:end]
}

func foldString(s string) string {
	return strings.Map(widthFold, s)
}
