package pseudo

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Alignment maps byte spans of a pseudonymized text back to the original it
// was made from ("되돌린 뒤 원문 기록과 다시 대조").
//
// Restore writes display names ("김지은") back, so a restored quote need not
// be a substring of an original that said "지은이가". Instead the span the
// model quoted in the pseudonymized text is mapped to the original span it
// came from, and that original slice is what gets stored.
//
// [추정] Pseudonymize 는 치환 위치를 남기지 않는다. 출력은 "원문 조각 그대로 + 토큰"이
// 번갈아 나오므로, 원문 조각을 차례로 맞추고 그 사이(토큰 자리)를 원문의 어느 구간으로
// 볼지는 "그 구간만 따로 가명 처리하면 같은 토큰이 나오는가"로 고른다. 여러 구간이 맞으면
// 가장 짧은 것. 구간만 떼면 문맥이 사라져 설명이 안 되는 드문 경우(사번: 뒤의 값 등)는
// 다음 원문 조각이 처음 나오는 자리로 잡고 Approximate 로 알린다.
type Alignment struct {
	// Source is the original after the same canonicalization Pseudonymize
	// applies first (NFC Hangul, half-width ASCII, no zero-width characters).
	// It equals the original for ordinary typed text; offsets refer to it.
	Source      string
	Approximate bool
	segs        []alignSeg
}

type alignSeg struct {
	sentStart, sentEnd int
	srcStart, srcEnd   int
	token              bool
}

// ErrAlign: the pseudonymized text is not derived from the original with this dictionary.
var ErrAlign = errors.New("pseudo: pseudonymized text does not match the original")

type piece struct {
	text  string
	token bool
	at    int // byte offset in the pseudonymized text
}

// Align builds the span map from original to pseudonymized, where
// pseudonymized is Pseudonymize(original, d).Text.
func Align(original, pseudonymized string, d Dict) (Alignment, error) {
	m, err := newMatcher(d.Entries)
	if err != nil {
		return Alignment{}, err
	}
	a := Alignment{Source: prepare(original)}
	pieces := splitTokens(pseudonymized)
	pos := 0
	for i, p := range pieces {
		if !p.token {
			if !strings.HasPrefix(a.Source[pos:], p.text) {
				return Alignment{}, ErrAlign
			}
			a.segs = append(a.segs, alignSeg{p.at, p.at + len(p.text), pos, pos + len(p.text), false})
			pos += len(p.text)
			continue
		}
		end, exact, ok := tokenEnd(a.Source, pos, p.text, nextPlain(pieces, i), m)
		if i == len(pieces)-1 {
			// The last token runs to the end of the original.
			end, exact, ok = len(a.Source), explains(a.Source[pos:], p.text, m), pos < len(a.Source)
		}
		if !ok {
			return Alignment{}, ErrAlign
		}
		a.Approximate = a.Approximate || !exact
		a.segs = append(a.segs, alignSeg{p.at, p.at + len(p.text), pos, end, true})
		pos = end
	}
	if pos != len(a.Source) {
		return Alignment{}, ErrAlign
	}
	return a, nil
}

// splitTokens cuts text into plain runs and well-formed tokens.
func splitTokens(text string) []piece {
	var out []piece
	last := 0
	for _, l := range tokenRe.FindAllStringIndex(text, -1) {
		if l[0] > last {
			out = append(out, piece{text: text[last:l[0]], at: last})
		}
		out = append(out, piece{text: text[l[0]:l[1]], token: true, at: l[0]})
		last = l[1]
	}
	if last < len(text) {
		out = append(out, piece{text: text[last:], at: last})
	}
	return out
}

// nextPlain is the plain run right after pieces[i], "" when another token or
// the end of the text follows.
func nextPlain(pieces []piece, i int) string {
	if i+1 < len(pieces) && !pieces[i+1].token {
		return pieces[i+1].text
	}
	return ""
}

// maxTokenSpan bounds how far a token's original span may reach when no
// plain run follows it. [추정] 사전 표기·이메일·URL 은 이 길이 안에 든다.
const maxTokenSpan = 512

// tokenEnd picks where the original span of token (starting at pos) ends.
func tokenEnd(src string, pos int, token, next string, m *matcher) (end int, exact, ok bool) {
	first := -1
	for x := pos + 1; x <= len(src) && x-pos <= maxTokenSpan; x++ {
		if x < len(src) && !utf8.RuneStart(src[x]) {
			continue
		}
		if !strings.HasPrefix(src[x:], next) {
			continue
		}
		if first < 0 {
			first = x
		}
		if explains(src[pos:x], token, m) {
			return x, true, true
		}
	}
	if first < 0 {
		return 0, false, false
	}
	return first, false, true
}

// explains: span, pseudonymized on its own, is exactly token (or already was it).
func explains(span, token string, m *matcher) bool {
	if span == token {
		return true
	}
	plain := removePatterns(span)
	ctx := []rune(plain)
	out := mapPlain(plain, func(seg string) string {
		replaced, _ := m.replace(seg, ctx, map[string]bool{})
		return replaced
	})
	return out == token
}

// Span maps the byte span [start, end) of the pseudonymized text to Source.
// A boundary inside a token widens to the whole original span of that token.
func (a Alignment) Span(start, end int) (int, int, bool) {
	if start < 0 || end < start {
		return 0, 0, false
	}
	var os, oe = -1, -1
	for _, s := range a.segs {
		if os < 0 && start >= s.sentStart && start < s.sentEnd {
			os = s.srcStart
			if !s.token {
				os += start - s.sentStart
			}
		}
		if end > s.sentStart && end <= s.sentEnd {
			oe = s.srcEnd
			if !s.token {
				oe = s.srcStart + (end - s.sentStart)
			}
		}
	}
	if os < 0 || oe < os {
		return 0, 0, false
	}
	return os, oe, true
}
