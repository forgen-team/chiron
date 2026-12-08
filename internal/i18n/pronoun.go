package i18n

import (
	"log"
	"regexp"
	"strings"
)

// 영어 AI 출력에서 팀원의 성별을 짐작하지 않는다("Said he wanted …", "himself/herself").
// 지시(aiOutputRule)로 막고, 그래도 남은 것은 NeutralPronouns 가 they 꼴로 바꾼다.
// 팀장이 쓴 원문 인용(quote)에는 쓰지 않는다 — 원문은 글자 그대로 둔다.
//
// 바꿀 때는 문법이 분명한 것만 바꾼다: 주어 they 에 동사를 맞추고("he is" → "they are",
// "he's been" → "they've been"), 같은 주어로 이어지는 동사도 맞춘다("and fixes them" → "and fix them").
// he 쪽과 she 쪽이 한 글에 같이 나오면(두 사람) they 로 바꾸면 누가 누군지 사라지므로 바꾸지 않고 로그만 남긴다.

const subjectMark = "\x00" // 이번에 they 로 바꾼 주어 표시(이어지는 동사 맞추기용), 끝에서 지운다.

const adverbs = `always|often|usually|never|also|still|just|sometimes|then|first|rarely|really|only`

var (
	// 주어 + be/have/do: 동사 일치까지 함께 바꾼다("he is" → "they are").
	pronounVerb = regexp.MustCompile(`(?i)\b(he|she)\s+(is|was|has|does|isn't|wasn't|hasn't|doesn't)\b`)
	// 주어 + (부사) + 현재형 3인칭 동사("she always asks" → "they always ask").
	pronounPresent = regexp.MustCompile(`(?i)\b(he|she)((?:\s+(?:` + adverbs + `))?)\s+([a-z]+s)\b`)
	pronounCont    = regexp.MustCompile(`(?i)\b(he|she)'(s|d|ll)(\s+[a-z]+)?\b`)
	pronounWord    = regexp.MustCompile(`(?i)\b(he|she|him|himself|herself|his|hers|her)\b`)
	heWords        = regexp.MustCompile(`(?i)\b(he|him|himself|his)\b|\bhe's\b`)
	sheWords       = regexp.MustCompile(`(?i)\b(she|herself|her|hers)\b|\bshe's\b`)
	// "her" 뒤가 이 낱말·문장 끝이면 목적격(them), 아니면 소유격(their).
	herObjectNext = regexp.MustCompile(`(?i)^(?:\s*(?:[.,;:!?)"'”’]|$)|\s+(?:to|for|about|with|from|on|in|at|by|and|or|that|if|when|what|why|how|the|a|an|again|first|back|up|out|off|before|after|directly|right)\b)`)

	// 바꾼 주어 뒤, 같은 문장에서 접속어 바로 다음의 3인칭 동사. then 뒤는 동사로 보고,
	// and·or·but·쉼표 뒤는 목적어가 시작될 때만 동사로 본다("and tests them" ↔ "docs and tests.").
	coordThen = regexp.MustCompile(`(?i)^([^.;!?\x00]*?(?:,\s*|\s+)(?:and\s+then|then)\s+(?:(?:` + adverbs + `)\s+)?)([a-z]+s)\b`)
	coordAnd  = regexp.MustCompile(`(?i)^([^.;!?\x00]*?(?:,\s*(?:and|or|but)?|\s+(?:and|or|but))\s+(?:(?:` + adverbs + `)\s+)?)([a-z]+s)(\s+(?:the|a|an|them|it|their|this|that|these|those|to|up|out|back|on|in|with|for|about|again|early|late|first)\b)`)
)

// "he's/she's" + 이 낱말이면 has(they've), 아니면 is(they're). 형용사로도 쓰이는 -ed 꼴은 넣지 않는다.
var hasParticiple = map[string]bool{
	"been": true, "got": true, "gotten": true, "done": true, "gone": true, "had": true, "made": true, "taken": true,
	"given": true, "seen": true, "said": true, "told": true, "asked": true, "started": true, "shared": true,
	"written": true, "sent": true, "spent": true, "kept": true, "led": true, "built": true, "become": true, "come": true,
	"already": true, "never": true, "just": true, "since": true,
}

var verbPlural = map[string]string{
	"is": "are", "was": "were", "has": "have", "does": "do",
	"isn't": "aren't", "wasn't": "weren't", "hasn't": "haven't", "doesn't": "don't",
}

// NeutralPronouns rewrites he/she/him/her/his/himself/herself in an English
// sentence to they/them/their/themselves, with the verbs agreeing. Text with
// Hangul is returned as is; so is text where he- and she-forms both appear
// (two people — the rewrite would merge them), with a log line.
func NeutralPronouns(s string) string {
	if s == "" || hasHangulRune(s) {
		return s
	}
	if heWords.MatchString(s) && sheWords.MatchString(s) {
		log.Printf("i18n: English AI text names two people by gendered pronouns; left as written")
		return s
	}
	s = pronounVerb.ReplaceAllStringFunc(s, func(m string) string {
		parts := strings.Fields(m)
		return subjectMark + matchCase(parts[0], "they") + " " + verbPlural[strings.ToLower(parts[1])]
	})
	s = pronounPresent.ReplaceAllStringFunc(s, func(m string) string {
		g := pronounPresent.FindStringSubmatch(m)
		verb := g[3]
		if base, ok := baseVerb(verb); ok {
			verb = base
		}
		return subjectMark + matchCase(g[1], "they") + g[2] + " " + verb
	})
	s = pronounCont.ReplaceAllStringFunc(s, func(m string) string {
		g := pronounCont.FindStringSubmatch(m)
		subj, suffix, next := g[1], strings.ToLower(g[2]), g[3]
		if suffix != "s" {
			return subjectMark + matchCase(subj, "they") + "'" + g[2] + next
		}
		if hasParticiple[strings.ToLower(strings.TrimSpace(next))] {
			return subjectMark + matchCase(subj, "they") + "'ve" + next
		}
		return subjectMark + matchCase(subj, "they") + "'re" + next
	})
	s = agreeCoordinated(s)
	s = strings.ReplaceAll(s, subjectMark, "")
	idx := pronounWord.FindAllStringIndex(s, -1)
	if idx == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		b.WriteString(s[last:m[0]])
		w := s[m[0]:m[1]]
		b.WriteString(matchCase(w, neutralFor(strings.ToLower(w), s[m[1]:])))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// agreeCoordinated puts the verbs that follow a rewritten subject in the same
// sentence into the plural ("They watch the alerts and fixes them" → "… and fix them").
func agreeCoordinated(s string) string {
	parts := strings.Split(s, subjectMark)
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		start := strings.IndexByte(p, ' ')
		if start < 0 {
			continue
		}
		head, rest := p[:start], p[start:]
		var b strings.Builder
		for {
			// 가까운 쪽 먼저(then 이 뒤에 있어도 앞의 and 를 건너뛰지 않게).
			g := coordThen.FindStringSubmatchIndex(rest)
			if a := coordAnd.FindStringSubmatchIndex(rest); a != nil && (g == nil || a[4] < g[4]) {
				g = a
			}
			if g == nil {
				break
			}
			b.WriteString(rest[:g[3]])
			b.WriteString(plainVerb(rest[g[4]:g[5]]))
			rest = rest[g[5]:]
		}
		b.WriteString(rest)
		parts[i] = head + b.String()
	}
	return strings.Join(parts, subjectMark)
}

func plainVerb(v string) string {
	if p, ok := verbPlural[strings.ToLower(v)]; ok {
		return matchCase(v, p)
	}
	if base, ok := baseVerb(v); ok {
		return base
	}
	return v
}

// baseVerb turns a third-person present verb into the plain form; false for
// words that only look like one ("this", "has" is handled above).
func baseVerb(v string) (string, bool) {
	l := strings.ToLower(v)
	switch {
	case l == "has":
		return v[:1] + "ave", true
	case l == "does":
		return v[:2], true
	case len(l) < 3, strings.HasSuffix(l, "ss"), strings.HasSuffix(l, "us"), strings.HasSuffix(l, "is"):
		return v, false
	case strings.HasSuffix(l, "ies") && len(l) > 4:
		return v[:len(v)-3] + "y", true
	case strings.HasSuffix(l, "ches"), strings.HasSuffix(l, "shes"), strings.HasSuffix(l, "sses"), strings.HasSuffix(l, "xes"), strings.HasSuffix(l, "oes"):
		return v[:len(v)-2], true
	}
	return v[:len(v)-1], true
}

func neutralFor(w, rest string) string {
	switch w {
	case "he", "she":
		return "they"
	case "him":
		return "them"
	case "himself", "herself":
		return "themselves"
	case "his", "hers":
		if herObjectNext.MatchString(rest) {
			return "theirs"
		}
		return "their"
	default: // her
		if herObjectNext.MatchString(rest) {
			return "them"
		}
		return "their"
	}
}

func matchCase(src, repl string) string {
	if src != "" && src[0] >= 'A' && src[0] <= 'Z' {
		return strings.ToUpper(repl[:1]) + repl[1:]
	}
	return repl
}

func hasHangulRune(s string) bool {
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 || r >= 0x1100 && r <= 0x11FF || r >= 0x3130 && r <= 0x318F {
			return true
		}
	}
	return false
}
