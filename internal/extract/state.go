package extract

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

type rawStateCandidate struct {
	AxisKey     string `json:"axis_key"`
	Quote       string `json:"quote"`
	QuoteKind   string `json:"quote_kind"`
	StatedLevel *int   `json:"stated_level"`
	// Level is not part of the contract: the user picks the level (지시 8).
	// It is decoded only so a filled level gets its own rejection reason.
	Level json.RawMessage `json:"level"`
}

func (v *validator) stateCandidates(raws []json.RawMessage) []StateCandidate {
	out := []StateCandidate{}
	seen := map[string]bool{}
	for i, raw := range raws {
		c, r, detail := v.stateCandidate(raw)
		if r == "" {
			key := fmt.Sprintf("%s|%d|%d", c.AxisKey, c.QuoteStart, c.QuoteEnd)
			switch {
			case seen[key]:
				r = ReasonDuplicate
			case len(out) >= MaxStateCandidates:
				r = ReasonTooMany
			}
			seen[key] = true
		}
		if r != "" {
			v.reject(SectionStateCandidates, i, r, detail)
			continue
		}
		out = append(out, c)
	}
	return out
}

func (v *validator) stateCandidate(raw json.RawMessage) (StateCandidate, Reason, string) {
	var rc rawStateCandidate
	if err := decodeStrict(raw, &rc); err != nil {
		return StateCandidate{}, ReasonBadShape, err.Error()
	}
	if len(rc.Level) > 0 && string(rc.Level) != "null" {
		return StateCandidate{}, ReasonLevelFilled, string(rc.Level)
	}
	axis, ok := v.axes[rc.AxisKey]
	switch {
	case !ok:
		return StateCandidate{}, ReasonUnknownAxis, rc.AxisKey
	case axis.Kind != AxisState:
		return StateCandidate{}, ReasonAxisKindMismatch, rc.AxisKey
	case rc.QuoteKind != QuoteSelfReport && rc.QuoteKind != QuoteUserAssessment:
		return StateCandidate{}, ReasonBadQuoteKind, rc.QuoteKind
	}
	start, end, r := v.checkQuote(rc.Quote)
	if r != "" {
		return StateCandidate{}, r, rc.Quote
	}
	quote := v.in.Note[start:end]
	// [추정] 상태 후보에는 민감 표시·기본 버림 경로가 없어, 라벨·진단명이 든 인용은 버린다.
	if hasLabel(quote) || hasDiagnosis(quote) {
		return StateCandidate{}, ReasonForbiddenInQuote, quote
	}
	// 정책 3(감정 자동 판정 금지): 팀장이 쓴 감정 평가는 상태 후보로 올리지 않는다.
	// 기본 버림으로 남기지 않는 까닭: 남기면 AI 가 감정 평가를 "단계를 매길 상태"로 다시 권하는 셈이고,
	// 팀장은 본 것을 근거로 상태 체크를 직접 적을 수 있다. 본인 말(self_report)은 그대로 둔다.
	if rc.QuoteKind == QuoteUserAssessment && hasEmotionAssessment(quote) {
		return StateCandidate{}, ReasonEmotionAssessment, quote
	}
	c := StateCandidate{AxisKey: rc.AxisKey, Quote: quote, QuoteStart: start, QuoteEnd: end, QuoteKind: rc.QuoteKind}
	c.StatedLevel = c.checkStatedLevel(rc.StatedLevel)
	return c, "", ""
}

// checkStatedLevel keeps stated_level only when the member said the number
// themselves and it appears in the quote (지시 8, "원문 근거 없는 단계 값 금지").
// A level without that basis is cleared, not used to drop the candidate: the
// axis and quote are still a valid candidate for the user to grade.
func (c *StateCandidate) checkStatedLevel(level *int) *int {
	if level == nil {
		return nil
	}
	var r Reason
	switch {
	case *level < StateLevelMin || *level > StateLevelMax:
		r = ReasonLevelOutOfRange
	case c.QuoteKind != QuoteSelfReport:
		r = ReasonLevelNotSelfReport
	case !quoteStatesLevel(c.Quote, *level):
		r = ReasonLevelNotInQuote
	}
	if r != "" {
		c.Adjusted = append(c.Adjusted, Adjustment{Field: "stated_level", Reason: r})
		return nil
	}
	n := *level
	return &n
}

var (
	digitRun = regexp.MustCompile(`[0-9]+(\.[0-9]+)?`)
	// Pseudonym tokens (⟦P3⟧) carry digits that are not levels.
	pseudoToken = regexp.MustCompile(`⟦[^⟧]*⟧`)
	// [추정] 한국어 고유어 수 + 단위("두 점", "세 단계")만 숫자 표현으로 본다.
	// 한자어("이점")는 다른 낱말과 겹쳐 쓰지 않는다.
	nativeLevel = map[int]*regexp.Regexp{
		1: regexp.MustCompile(`한 ?(점|단계|칸)`),
		2: regexp.MustCompile(`두 ?(점|단계|칸)`),
		3: regexp.MustCompile(`세 ?(점|단계|칸)`),
		4: regexp.MustCompile(`네 ?(점|단계|칸)`),
		5: regexp.MustCompile(`다섯 ?(점|단계|칸)`),
	}
)

// quoteStatesLevel reports whether the quote spells out the level: a
// standalone integer equal to it (not part of "12" or "2.5"), or a native
// Korean count word with a unit.
// [추정] "5점 중 2" 처럼 척도 숫자도 함께 맞는다. 의미까지 가리지 않고
// "원문에 그 숫자가 명시돼 있다"만 확인한다.
func quoteStatesLevel(quote string, level int) bool {
	quote = pseudoToken.ReplaceAllString(quote, " ")
	want := strconv.Itoa(level)
	for _, m := range digitRun.FindAllString(quote, -1) {
		if m == want {
			return true
		}
	}
	return nativeLevel[level].MatchString(quote)
}
