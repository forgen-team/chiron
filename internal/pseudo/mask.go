package pseudo

import (
	"fmt"
	"sort"
	"strings"
)

// 가리기(설계 결정 19, 2026-12-03): 사전에 없는 이름 후보 때문에 자동 전송을 보류하지 않고,
// 그 낱말을 ⟦X1⟧ 같은 토큰으로 가려서 보낸다. 더 가리는 쪽이라 새는 것은 늘지 않는다.
// 가린 원문은 Table 에만 있어(로컬) 답을 되돌릴 때 쓰고, 전송 기록에는 토큰만 남는다.

// MaskPrefix is the token letters of a masked word (⟦X1⟧ …).
const MaskPrefix = "X"

// FindingMasked: a hold finding that was masked instead of holding the send
// (informational; ai_calls keeps only the kind).
const FindingMasked FindingKind = "masked"

// Masker numbers masked words across the inputs of one call: the same word
// gets the same token everywhere.
type Masker struct {
	tokens map[string]string // normalized word → token
	Table  Table             // token → word as first written
	Words  []string          // masked words in first-seen order
}

// NewMasker starts an empty numbering.
func NewMasker() *Masker { return &Masker{tokens: map[string]string{}, Table: Table{}} }

// Mask replaces the hold findings (name candidates, glued surfaces) of text
// with mask tokens. Longer words go first so "김가람" is not split by "가람".
// Tokens already in the text are never rewritten.
func (k *Masker) Mask(text string, findings []Finding) string {
	words := []string{}
	for _, f := range findings {
		if (f.Kind == FindingNameCandidate || f.Kind == FindingGlued) && strings.TrimSpace(f.Text) != "" {
			words = append(words, f.Text)
		}
	}
	if len(words) == 0 {
		return text
	}
	sort.SliceStable(words, func(i, j int) bool { return len([]rune(words[i])) > len([]rune(words[j])) })
	for _, w := range words {
		token := k.token(w)
		text = mapPlain(text, func(seg string) string { return strings.ReplaceAll(seg, w, token) })
	}
	return text
}

func (k *Masker) token(word string) string {
	key := normKey(word)
	if t, ok := k.tokens[key]; ok {
		return t
	}
	t := fmt.Sprintf("⟦%s%d⟧", MaskPrefix, len(k.tokens)+1)
	k.tokens[key], k.Table[t] = t, word
	k.Words = append(k.Words, word)
	return t
}

// IsHoldOnly reports whether findings would only hold the send (no leak):
// then masking can let it go.
func IsHoldOnly(findings []Finding) bool {
	hold := false
	for _, f := range findings {
		switch f.Kind {
		case FindingSurnameJoined, FindingMasked:
		case FindingNameCandidate, FindingGlued:
			hold = true
		default:
			return false
		}
	}
	return hold
}

// NormKey is the comparison key of a word (case, width and separators folded) —
// the same one the exception list and the dictionary use.
func NormKey(s string) string { return normKey(s) }
