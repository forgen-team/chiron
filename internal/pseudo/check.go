package pseudo

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
)

// FindingKind classifies a leak-check hit.
type FindingKind string

const (
	FindingDictLeak      FindingKind = "dict_leak"      // ① dictionary surface still present → 중단
	FindingPattern       FindingKind = "pattern"        // ② auto-removal pattern still present → 중단
	FindingNameCandidate FindingKind = "name_candidate" // ③ name not in the dictionary → 보류
	// FindingGlued: a dictionary surface glued to a preceding non-surname word
	// ("대지은", "xJieun"). Not replaced by the start-boundary rule, so it is
	// held instead of passing as clean → 보류.
	FindingGlued FindingKind = "glued_surface"
	// FindingSurnameJoined: informational, does not block. A surname syllable
	// in front of a given-name surface was replaced with it ("박지은" → ⟦P1⟧).
	FindingSurnameJoined FindingKind = "surname_joined"
)

// Finding is one leak-check hit, stored as ai_calls.leak_check hits.
type Finding struct {
	Kind  FindingKind `json:"kind"`
	Text  string      `json:"text"`            // the offending text (candidate name without its honorific)
	Token string      `json:"token,omitempty"` // dict_leak: the token it should have become; pattern: ⟦EMAIL⟧ …
}

// Check runs the leak check on text that is about to be sent. Run it on
// the final outbound text (prompt included) even when every part went through
// Pseudonymize. An error means the dictionary is unusable — do not send.
func Check(text string, d Dict) ([]Finding, error) {
	m, err := newMatcher(d.Entries)
	if err != nil {
		return nil, err
	}
	return check(prepare(text), m, d.Exceptions), nil
}

// Gate turns findings into the send decision: ErrLeak if anything must be
// stopped, ErrHold if only name candidates remain, nil when sending is allowed.
func Gate(findings []Finding) error {
	stop, hold := 0, 0
	for _, f := range findings {
		switch f.Kind {
		case FindingSurnameJoined:
		case FindingNameCandidate, FindingGlued:
			hold++
		default:
			stop++
		}
	}
	switch {
	case stop > 0:
		return fmt.Errorf("%w: %d hit(s)", ErrLeak, stop)
	case hold > 0:
		return fmt.Errorf("%w: %d candidate(s)", ErrHold, hold)
	}
	return nil
}

func check(text string, m *matcher, exceptions []string) []Finding {
	skip := exceptionKeys(exceptions)
	var out []Finding
	ctx := []rune(text)
	eachPlain(text, func(seg string) {
		src := []rune(seg)
		for _, x := range m.findAll(src, ctx) {
			f := Finding{Kind: FindingDictLeak, Text: string(src[x.start:x.end]), Token: x.token}
			if x.glued {
				if skip[normKey(f.Text)] {
					continue
				}
				f.Kind = FindingGlued
			}
			out = append(out, f)
		}
		for _, p := range autoPatterns {
			for _, h := range findPattern(p, seg) {
				out = append(out, Finding{Kind: FindingPattern, Text: seg[h.start:h.end], Token: h.token})
			}
		}
	})
	return append(out, nameCandidates(text, m.keys, skip)...)
}

// exceptionKeys normalizes the "이름이 아니에요" list; it suppresses only
// hold findings, never dictionary or pattern leaks.
func exceptionKeys(exceptions []string) map[string]bool {
	skip := map[string]bool{}
	for _, e := range exceptions {
		skip[normKey(e)] = true
	}
	return skip
}

// Name-candidate rules (자동 제안): 한글 2~3자 + 호칭, 영문 대문자 이름.
// @handles are removed, so a surviving one is already a pattern hit.
// [추정] 호칭 앞 한 칸 띄어쓰기("김민수 씨")를 허용한다 — 맞춤법상 띄어 쓰는 게 표준이라서.
// [추정] 영문은 "Jane님"처럼 호칭이 붙은 낱말과, 대문자로 시작하는 두 낱말("Jane Doe")만 본다.
// 한 낱말짜리 대문자 단어(Slack, Jira)까지 잡으면 거의 모든 글이 보류되기 때문.
var (
	koNameRe = regexp.MustCompile(`(?:^|[^가-힣])([가-힣]{2,3}) ?(?:님|씨|매니저|선배)`)
	enHonRe  = regexp.MustCompile(`\b([A-Z][a-z]{1,15}) ?(?:님|씨|매니저|선배)`)
	enFullRe = regexp.MustCompile(`\b([A-Z][a-z]{1,15} [A-Z][a-z]{1,15})\b`)
)

// koStopwords are common words that precede an honorific but are not names.
// [추정] 직함·일반 명사·관형어 목록. 빠진 낱말은 사용자가 "이름이 아니에요"로 예외에 넣는다.
var koStopwords = toSet(
	"고객", "선생", "손님", "여러분", "아버", "어머", "부모", "아저", "아가", "마음",
	"사장", "부장", "과장", "차장", "대리", "실장", "본부장", "대표", "이사", "상무", "전무", "회장",
	"교수", "기사", "담당자", "관리자", "개발자", "작가", "의사", "변호사",
	"우리", "이번", "저번", "다른", "같은", "오늘", "어제", "내일", "모든", "많은", "여러", "친한",
	"담당", "회사", "동료", "신입", "경력", "사수", "직속", "전임", "후임", "그분", "이분", "저분",
)

// koTitles: a name part ending with a title ("김선배님", "매니저님") is a
// title, not an unregistered name.
var koTitles = []string{"선배", "매니저", "팀장", "부장", "과장", "차장", "대리", "실장", "프로", "책임", "선임", "수석", "주임"}

// enStopFirst: sentence-start words that make "The Team" look like a name.
var enStopFirst = toSet("The", "This", "That", "These", "Those", "Our", "My", "Your", "Its", "An", "In", "On", "At", "For", "And", "But", "If", "When", "Dear", "Hi", "Hello")

func nameCandidates(text string, dictKeys, exceptions map[string]bool) []Finding {
	skip := maps.Clone(exceptions)
	var out []Finding
	add := func(name string) {
		key := normKey(name)
		if skip[key] || dictKeys[key] {
			return
		}
		skip[key] = true // report each candidate once
		out = append(out, Finding{Kind: FindingNameCandidate, Text: name})
	}
	for _, name := range submatches(koNameRe, text) {
		if !koStopwords[name] && !hasTitleSuffix(name) {
			add(name)
		}
	}
	for _, name := range submatches(enHonRe, text) {
		add(name)
	}
	for _, name := range submatches(enFullRe, text) {
		if !enStopFirst[strings.Fields(name)[0]] {
			add(name)
		}
	}
	return out
}

func submatches(re *regexp.Regexp, text string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

func hasTitleSuffix(name string) bool {
	for _, t := range koTitles {
		if strings.HasSuffix(name, t) {
			return true
		}
	}
	return false
}

func toSet(words ...string) map[string]bool {
	s := make(map[string]bool, len(words))
	for _, w := range words {
		s[w] = true
	}
	return s
}
