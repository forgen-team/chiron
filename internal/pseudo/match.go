package pseudo

import (
	"fmt"
	"sort"
	"strings"
)

// particles may follow a surface directly ("지은이가", "민수님은", "Jieun한테").
// The check is a prefix match on jamo, so chained particles ("이한테는") and
// copula forms ("지은인데" ← "이", "지은임") are covered by their first item.
// lists 이/가/은/는/을/를/의/에게/한테/랑/이랑/님/씨/이가/이는 ….
// [추정] 나머지(와/과/도/만/아/야/로/부터/까지/처럼/보다/하고/께/였/예/라고/군/양)는
// 흔한 조사·호칭을 더했다. 짧은 조사("도", "만")는 "지은도서관"처럼 과잉 치환을
// 낼 수 있지만, 과잉 치환은 새는 쪽이 아니라서 받아들인다.
var particles = []string{
	"이", "가", "은", "는", "을", "를", "의", "에", "께", "한테", "랑",
	"와", "과", "도", "만", "아", "야", "로", "으로", "부터", "까지", "처럼",
	"보다", "하고", "였", "예", "라고", "님", "씨", "군", "양",
}

var particleJamo = func() [][]rune {
	out := make([][]rune, len(particles))
	for i, p := range particles {
		out[i] = normalize([]rune(p)).folded
	}
	return out
}()

type compiledEntry struct {
	token string
	pat   []rune
}

// matcher finds dictionary surfaces, longest first ("김지은" before "지은").
type matcher struct {
	entries []compiledEntry
	keys    map[string]bool // normalized surfaces, to skip candidates already in the dictionary
}

type match struct {
	start, end int // rune range in the source segment
	token      string
	// joined: a surname syllable glued in front was taken into the match
	// ("박지은" for surface "지은"). glued: the surface is glued to a word that is
	// not a surname ("대지은") — not replaced, the leak check holds it.
	joined, glued bool
}

func newMatcher(entries []Entry) (*matcher, error) {
	m := &matcher{keys: map[string]bool{}}
	owner := map[string]string{}
	for _, e := range entries {
		if err := ValidateEntry(e); err != nil {
			return nil, err
		}
		key := normKey(e.Surface)
		if prev, ok := owner[key]; ok {
			if prev != e.Token {
				return nil, fmt.Errorf("%w: surface %q maps to both %s and %s", ErrInvalidDict, e.Surface, prev, e.Token)
			}
			continue
		}
		owner[key] = e.Token
		m.keys[key] = true
		n := normalize([]rune(e.Surface))
		m.entries = append(m.entries, compiledEntry{token: e.Token, pat: n.folded})
	}
	sort.SliceStable(m.entries, func(i, j int) bool { return len(m.entries[i].pat) > len(m.entries[j].pat) })
	return m, nil
}

// Every dictionary surface matches case-insensitively, short ones too: "kim",
// "KIM" and "Kim" are the same registered name (2026-11-30 decision — a leak
// is worse than a common word that happens to be a registered name, e.g. a
// member "May" or initials "JE" also hide "may" / "je"). Only registered
// surfaces are matched; ordinary words are never added on their own.
// findAll returns non-overlapping leftmost-longest matches in src, including
// glued ones (see match) so the caller can never treat "not replaced" as clean.
// A surface glued to the rune before it is judged by wordVerdict first
// (notname.go): "전송이" is the word "전송" + '이', not a surname + "송이".
// ctx is the whole text src was cut from, for that judgment.
func (m *matcher) findAll(src, ctx []rune) []match {
	n := normalize(src)
	var out []match
	lastEnd := 0
	for i := 0; i < len(n.folded); {
		ce, ok := m.matchAt(n, i)
		if !ok {
			i++
			continue
		}
		end := i + len(ce.pat)
		x := match{start: n.orig[i], end: n.orig[end-1] + 1, token: ce.token}
		if !boundaryBefore(n, i) {
			v := verdictName
			if x.start-1 >= lastEnd {
				v = wordVerdict(src, x.start, x.end, ctx)
			}
			switch {
			case v == verdictWord:
				i = end
				continue
			case v == verdictUnsure:
				x.start, x.glued = x.start-1, true
			case surnameBefore(src, n, i, lastEnd):
				x.start, x.joined = x.start-1, true
			default:
				x.start, x.glued = x.start-1, true
			}
		}
		out = append(out, x)
		lastEnd = x.end
		i = end
	}
	return out
}

// matchAt finds the longest entry at i whose end boundary holds. The
// start boundary is judged by findAll.
func (m *matcher) matchAt(n normText, i int) (compiledEntry, bool) {
	if !alignedStart(n, i) {
		return compiledEntry{}, false
	}
	for _, ce := range m.entries {
		end := i + len(ce.pat)
		if end > len(n.folded) || string(n.folded[i:end]) != string(ce.pat) {
			continue
		}
		if alignedEnd(n, end) && boundaryAfter(n, end) {
			return ce, true
		}
	}
	return compiledEntry{}, false
}

// surnames: [추정] 흔한 한국 성씨 1자. 사전에 이름만("지은") 있을 때 바로 앞에 붙은
// 성("박지은")은 같은 사람의 성+이름일 가능성이 높아 함께 치환한다. 다른 사람일 수도
// 있어서 Finding(surname_joined)으로 남긴다. 성씨가 아닌 글자가 붙으면 보류한다.
// 성씨 글자라도 "낱말 + 조사"로 읽히면("전송"+"이") 먼저 wordVerdict 가 거른다(notname.go).
var surnames = toSet(strings.Split("김 이 박 최 정 강 조 윤 장 임 한 오 서 신 권 황 안 송 류 전 홍 고 문 양 손 배 백 허 유 남 심 노 하 곽 성 차 주 우 구 민 진 나 지 엄 채 원 천 방 공 현 함 변 염 여 추 도 소 석 선 설 마 길 연 위 표 명 기 반 왕 금 옥 육 인 맹 제 모 탁 국 어 은 편 용", " ")...)

// surnameBefore: the source rune right before the match is a surname syllable
// that itself starts a word, the surface is Hangul, and the surname is not
// part of the previous match.
func surnameBefore(src []rune, n normText, i, lastEnd int) bool {
	p := n.orig[i] - 1
	if p < lastEnd || n.orig[i]-n.orig[i-1] != 1 || !isHangulSyllable(src[n.orig[i]]) {
		return false
	}
	if !surnames[string(src[p])] {
		return false
	}
	return p == 0 || isSeparator(src[p-1]) || !isWordRune(src[p-1])
}

func isHangulSyllable(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }

// alignedStart/alignedEnd keep a match on whole source runes, so "지은" never
// matches the jamo inside "지으니" (ㅈㅣㅇㅡ|ㄴㅣ).
func alignedStart(n normText, i int) bool { return i == 0 || n.orig[i-1] != n.orig[i] }
func alignedEnd(n normText, e int) bool   { return e == len(n.orig) || n.orig[e] != n.orig[e-1] }

// boundaryBefore: start of segment, a separator, or a non-word rune before.
// "박지은" therefore does not match a lone "지은" entry; the name-candidate
// check catches "박지은님" instead.
func boundaryBefore(n normText, i int) bool {
	return i == 0 || n.orig[i]-n.orig[i-1] > 1 || !isWordRune(n.folded[i-1])
}

// boundaryAfter: the next rune is a separator, punctuation, end of
// text, or the start of a particle. "지은행" is not a match.
func boundaryAfter(n normText, e int) bool {
	if e == len(n.folded) || n.orig[e]-n.orig[e-1] > 1 || !isWordRune(n.folded[e]) {
		return true
	}
	rest := n.folded[e:]
	for _, p := range particleJamo {
		if len(rest) >= len(p) && string(rest[:len(p)]) == string(p) {
			return true
		}
	}
	return false
}

// replace substitutes every non-glued match in seg, records the tokens used,
// and reports surname joins. Particles stay after the token ("지은이가" → "⟦P3⟧이가").
// ctx is the whole text seg was cut from (see findAll).
func (m *matcher) replace(seg string, ctx []rune, used map[string]bool) (string, []Finding) {
	src := []rune(seg)
	var b strings.Builder
	var joins []Finding
	last := 0
	for _, x := range m.findAll(src, ctx) {
		if x.glued {
			continue
		}
		if x.joined {
			joins = append(joins, Finding{Kind: FindingSurnameJoined, Text: string(src[x.start:x.end]), Token: x.token})
		}
		b.WriteString(string(src[last:x.start]))
		b.WriteString(x.token)
		used[x.token] = true
		last = x.end
	}
	b.WriteString(string(src[last:]))
	return b.String(), joins
}
