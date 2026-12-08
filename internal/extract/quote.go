package extract

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// normText is a normalized string plus, for every byte of it, the byte span
// of the source rune in the original text. It lets a match in normalized
// space be mapped back to an exact slice of the original note.
type normText struct {
	text     string
	srcStart []int
	srcEnd   []int
}

// normalizeRune folds quote marks that models commonly swap.
// [추정] 문서는 "공백 정규화 후"만 정했다. 모델이 곧은·굽은 따옴표와 낫표(「」『』)를
// 서로 바꿔 쓰는 일이 잦아 같은 글자로 본다. 그 밖의 글자(전각·NFC 등)는 바꾸지 않는다.
func normalizeRune(r rune) rune {
	switch r {
	case '“', '”', '„', '‟', '〝', '〞', '＂', '「', '」', '『', '』':
		return '"'
	case '‘', '’', '‚', '‛', '＇':
		return '\''
	}
	return r
}

// normalize collapses every run of Unicode whitespace to one ASCII space and
// folds quote marks, keeping a byte map back to s.
func normalize(s string) normText {
	var b strings.Builder
	var starts, ends []int
	inSpace := false
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		next := i + size
		if unicode.IsSpace(r) {
			if inSpace {
				ends[len(ends)-1] = next
				i = next
				continue
			}
			inSpace = true
			r = ' '
		} else {
			inSpace = false
			r = normalizeRune(r)
		}
		b.WriteRune(r) // strings.Builder.WriteRune always returns a nil error.
		for k := 0; k < utf8.RuneLen(r); k++ {
			starts = append(starts, i)
			ends = append(ends, next)
		}
		i = next
	}
	return normText{text: b.String(), srcStart: starts, srcEnd: ends}
}

// cleanQuote trims whitespace and a leading/trailing ellipsis.
// [추정] 모델이 잘라 낸 인용 앞뒤에 "…"를 붙이는 일이 잦다. 앞뒤 말줄임만 떼고
// 가운데 말줄임(건너뛴 인용)은 그대로 둬서 원문과 맞지 않게 한다.
func cleanQuote(q string) string {
	q = strings.TrimSpace(q)
	for {
		before := q
		for _, e := range []string{"…", "...", "⋯"} {
			q = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(q, e), e))
		}
		if q == before {
			return q
		}
	}
}

// locate finds quote in the normalized note and returns the byte span of the
// matching original text. ok is false when the quote is not a substring.
func (n normText) locate(quote string) (start, end int, ok bool) {
	q := normalize(cleanQuote(quote)).text
	if q == "" {
		return 0, 0, false
	}
	i := strings.Index(n.text, q)
	if i < 0 {
		return 0, 0, false
	}
	return n.srcStart[i], n.srcEnd[i+len(q)-1], true
}

// quoteRunes counts the runes of the cleaned, whitespace-collapsed quote.
func quoteRunes(quote string) int {
	return utf8.RuneCountInString(normalize(cleanQuote(quote)).text)
}

// LocateQuote finds quote in text the way Parse checks evidence quotes
// (whitespace runs collapsed, quote marks folded, leading/trailing ellipsis
// dropped) and returns the byte span of the matching original text. Other
// contracts (internal/judgecheck) use it so every model quote is checked
// against the pseudonymized text that was sent by the same rule.
func LocateQuote(text, quote string) (start, end int, ok bool) {
	return normalize(text).locate(quote)
}

// QuoteRunes counts the runes of a quote as Parse measures it.
func QuoteRunes(quote string) int { return quoteRunes(quote) }
