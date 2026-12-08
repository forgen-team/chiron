package pseudo

import (
	"strings"
	"unicode"
)

// prepare rewrites outbound text into one canonical spelling before any
// matching: NFD Hangul (conjoining jamo, e.g. text pasted from macOS file
// names) is composed, full-width ASCII is folded to half-width, and invisible
// zero-width characters are dropped. Without this, "０１０－１２３４…" or an
// NFD "지은이가" would slip past the regexes and the particle rule.
func prepare(text string) string {
	src := []rune(text)
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		r := src[i]
		if isZeroWidth(r) {
			continue
		}
		if s, n := composeAt(src, i); n > 0 {
			b.WriteRune(s)
			i += n - 1
			continue
		}
		b.WriteRune(widthFold(r))
	}
	return b.String()
}

// composeAt composes a conjoining L+V(+T) sequence starting at i into one
// syllable; n is the number of runes consumed (0 when nothing composes).
func composeAt(src []rune, i int) (rune, int) {
	if i+1 >= len(src) || !isCho(src[i]) || !isJung(src[i+1]) {
		return 0, 0
	}
	s := 0xAC00 + ((src[i]-0x1100)*21+(src[i+1]-0x1161))*28
	if i+2 < len(src) && isJong(src[i+2]) {
		return s + (src[i+2] - 0x11A7), 3
	}
	return s, 2
}

func isCho(r rune) bool  { return r >= 0x1100 && r <= 0x1112 }
func isJung(r rune) bool { return r >= 0x1161 && r <= 0x1175 }
func isJong(r rune) bool { return r >= 0x11A8 && r <= 0x11C2 }

func isZeroWidth(r rune) bool {
	return r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF
}

// widthFold maps full-width ASCII (U+FF01–FF5E) and the ideographic space to
// their half-width forms.
func widthFold(r rune) rune {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E:
		return r - 0xFEE0
	case r == 0x3000:
		return ' '
	}
	return r
}

// Compatibility jamo, indexed like the Unicode syllable decomposition.
var (
	choJamo  = []rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")
	jongJamo = []rune("ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ")
)

// toJamo splits a Hangul syllable (or a conjoining jamo) into compatibility
// jamo, so "지은", NFD "지은" and separately typed "ㅈㅣㅇㅡㄴ" compare equal
// (자모 분리 후 비교). Other runes are returned as is.
func toJamo(r rune) []rune {
	switch {
	case r >= 0xAC00 && r <= 0xD7A3:
		s := r - 0xAC00
		out := []rune{choJamo[s/588], 0x314F + (s%588)/28}
		if t := s % 28; t > 0 {
			out = append(out, jongJamo[t-1])
		}
		return out
	case isCho(r):
		return []rune{choJamo[r-0x1100]}
	case isJung(r):
		return []rune{0x314F + (r - 0x1161)}
	case isJong(r):
		return []rune{jongJamo[r-0x11A8]}
	}
	return []rune{r}
}

// isSeparator: runes skipped when matching, so "김 지은", "Ji-eun" and
// "지.은" still match their dictionary surface (공백 변형).
// [추정] 공백 외에 . · - _ 도 구분 기호로 본다 — 이름 사이에 끼워 쓰는 흔한 변형이라서.
func isSeparator(r rune) bool {
	if unicode.IsSpace(r) || isZeroWidth(r) {
		return true
	}
	switch r {
	case '.', '·', '-', '_', '・', '‧':
		return true
	}
	return false
}

// normText is a matching view of a rune slice: separators removed, width
// folded, Hangul split into jamo. orig[i] is the index in the source slice of
// the rune normalized rune i came from.
type normText struct {
	folded []rune // lower-cased
	orig   []int
}

func normalize(src []rune) normText {
	var n normText
	for i, r := range src {
		if isSeparator(r) {
			continue
		}
		for _, j := range toJamo(widthFold(r)) {
			n.folded = append(n.folded, unicode.ToLower(j))
			n.orig = append(n.orig, i)
		}
	}
	return n
}

// normKey is the comparison key used for dictionary conflicts and exceptions.
func normKey(s string) string { return string(normalize([]rune(s)).folded) }

func runeCountNoSep(s string) int {
	n := 0
	for _, r := range s {
		if !isSeparator(r) {
			n++
		}
	}
	return n
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
