package pseudo

import (
	"regexp"
	"strings"
)

// autoPattern is one rule. When the regex has a capture group, only group
// 1 is replaced (the rest is context such as "사번:"). digitBounded rejects a
// match glued to more digits, so "0101234567890123" is not read as a phone.
type autoPattern struct {
	token        string
	re           *regexp.Regexp
	digitBounded bool
}

// autoPatterns run in order: email and URL before handle (an email contains
// "@"), ID-shaped numbers before phone.
// [추정] 사번은 형태가 회사마다 달라서 "사번/사원번호/직번" 같은 낱말 뒤의 값과,
// 9자리 이상 숫자열만 지운다. 8자리 날짜(20261125)는 남긴다.
// [추정] 도메인은 흔한 최상위 도메인 목록으로만 찾는다 — "config.json" 같은 파일 이름 오탐을 피하려고.
var autoPatterns = []autoPattern{
	{"⟦EMAIL⟧", regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`), false},
	{"⟦URL⟧", regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>"'()\[\]{}⟦⟧]+`), false},
	{"⟦URL⟧", regexp.MustCompile(`(?i)\b[a-z0-9](?:[a-z0-9\-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9\-]*[a-z0-9])?)*\.(?:com|net|org|io|kr|co|dev|app|ai|me|so|biz|info|xyz|cloud|tech|site|gg|us|jp)\b(?:/[^\s<>"'()⟦⟧]*)?`), false},
	{"⟦ID⟧", regexp.MustCompile(`\d{6}\s?-\s?[1-8]\d{6}`), true},                 // 주민·외국인등록번호
	{"⟦ID⟧", regexp.MustCompile(`\d{4}[\s\-]\d{4}[\s\-]\d{4}[\s\-]\d{4}`), true}, // 카드번호 형태
	{"⟦ID⟧", regexp.MustCompile(`\d{3}-\d{2}-\d{5}`), true},                      // 사업자등록번호
	{"⟦ID⟧", regexp.MustCompile(`(?:사번|사원번호|직원번호|직번)\s*[:：]?\s*([A-Za-z0-9\-]{3,})`), false},
	{"⟦PHONE⟧", regexp.MustCompile(`(?:\+82[\s\-]?|0)(?:1[016789]|2|[3-6][1-5]|70)[\s\-.)]?\d{3,4}[\s\-.]?\d{4}`), true},
	{"⟦PHONE⟧", regexp.MustCompile(`1[5-9]\d{2}-\d{4}`), true}, // 대표번호 1588-0000
	{"⟦ID⟧", regexp.MustCompile(`\d{9,}`), true},
	{"⟦HANDLE⟧", regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.@])(@[\p{L}\p{N}][\p{L}\p{N}._\-]*)`), false},
	{"⟦TICKET⟧", regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,9}-\d{1,6}\b`), false},
}

// patternMatch is one auto-removal hit as a byte range of the searched segment.
type patternMatch struct {
	start, end int
	token      string
}

// findPattern returns the hits of p in seg.
func findPattern(p autoPattern, seg string) []patternMatch {
	var out []patternMatch
	for _, loc := range p.re.FindAllStringSubmatchIndex(seg, -1) {
		start, end := loc[0], loc[1]
		if len(loc) >= 4 && loc[2] >= 0 {
			start, end = loc[2], loc[3]
		}
		if p.digitBounded && (digitBefore(seg, start) || digitAfter(seg, end)) {
			continue
		}
		out = append(out, patternMatch{start: start, end: end, token: p.token})
	}
	return out
}

// removePatterns applies every rule in order. Tokens produced by an
// earlier rule are protected from the later ones.
func removePatterns(text string) string {
	for _, p := range autoPatterns {
		text = mapPlain(text, func(seg string) string {
			hits := findPattern(p, seg)
			if len(hits) == 0 {
				return seg
			}
			var b strings.Builder
			last := 0
			for _, h := range hits {
				b.WriteString(seg[last:h.start])
				b.WriteString(h.token)
				last = h.end
			}
			b.WriteString(seg[last:])
			return b.String()
		})
	}
	return text
}

// prepare has already folded full-width digits, so an ASCII byte test suffices.
func digitBefore(s string, i int) bool { return i > 0 && isASCIIDigit(s[i-1]) }
func digitAfter(s string, i int) bool  { return i < len(s) && isASCIIDigit(s[i]) }
func isASCIIDigit(c byte) bool         { return c >= '0' && c <= '9' }
