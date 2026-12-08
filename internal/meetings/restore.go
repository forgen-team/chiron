package meetings

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

var logf = log.Printf

// restorer maps validated candidates (quotes in the pseudonymized note) back
// to the owner's own words.
//
// 재대조 [추정]: Restore 는 토큰을 표시 이름("김지은")으로 바꾸므로 되돌린 인용이
// "지은이가"라고 쓴 원문의 부분 문자열이 아닐 수 있다. 그래서 인용의 위치(가명본 기준
// 바이트 구간, extract.Parse 가 돌려줌)를 pseudo.Align 으로 원문 구간에 대응시키고, 그
// 원문 조각 자체를 인용으로 저장한다. 그 조각이 지금 원문의 같은 자리에 그대로 있는지
// 다시 확인해 QuoteVerified 를 정한다. 대응이 안 되면(드문 경우) 되돌린 인용을 보이되
// 고쳐서 승인해야 저장된다(원문에 없는 인용은 근거가 되지 않음).
type restorer struct {
	note    string
	align   pseudo.Alignment
	aligned bool
	table   pseudo.Table
	hyps    map[string]string
}

func newRestorer(x extraction, reply aisend.Reply) *restorer {
	r := &restorer{note: x.source, table: reply.Table, hyps: map[string]string{}}
	a, err := reply.Align(0)
	if err == nil {
		r.align, r.aligned = a, true
	} else {
		logf("meetings: align note: %v", err)
	}
	for _, h := range x.hyps {
		r.hyps[h.ID] = h.Statement
	}
	return r
}

// quote returns the original text for the sent span [start, end), its byte
// span in the note, and whether it was verified against the note.
func (r *restorer) quote(sent string, start, end int, issues *[]string) (string, int, int, bool) {
	if r.aligned {
		if os, oe, ok := r.align.Span(start, end); ok {
			q := strings.TrimSpace(r.align.Source[os:oe])
			if at := locateAround(r.note, q, os); at >= 0 {
				return q, at, at + len(q), true
			}
		}
	}
	restored := restoreText(sent, r.table, issues)
	if at := strings.Index(r.note, restored); at >= 0 && restored != "" {
		return restored, at, at + len(restored), true
	}
	return restored, -1, -1, false
}

// locateAround finds q in note, preferring the occurrence at hint (Source and
// note differ only when the note had NFD Hangul or full-width ASCII).
func locateAround(note, q string, hint int) int {
	if q == "" {
		return -1
	}
	if hint >= 0 && hint+len(q) <= len(note) && note[hint:hint+len(q)] == q {
		return hint
	}
	return strings.Index(note, q)
}

func (r *restorer) candidate(c extract.Candidate) (store.NewCandidate, error) {
	issues := []string{}
	quote, qs, qe, ok := r.quote(c.Quote, c.QuoteStart, c.QuoteEnd, &issues)
	p := Payload{
		AxisKey: c.AxisKey, Mode: c.Mode, Grade: c.Grade,
		Quote: quote, QuoteVerified: ok, QuoteStart: qs, QuoteEnd: qe,
		Situation: restoreText(c.Situation, r.table, &issues), SituationNew: c.SituationNew,
		Behavior: restoreText(c.Behavior, r.table, &issues),
		Relation: c.Relation, Polarity: c.Polarity, HypothesisID: c.HypothesisID, HypothesisStatement: r.hyps[c.HypothesisID],
		ProposedStatement:  restoreText(c.ProposedStatement, r.table, &issues),
		UserInterpretation: c.UserInterpretation, Explained: c.Explained, SensitiveFlags: c.SensitiveFlags, SensitiveAxis: c.SensitiveAxis,
		DefaultDiscard: c.DefaultDiscard, ScenarioID: c.ScenarioID, Adjusted: c.Adjusted, NeedsCheck: issues,
	}
	if p.Adjusted == nil {
		p.Adjusted = []extract.Adjustment{}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return store.NewCandidate{}, fmt.Errorf("encode candidate: %w", err)
	}
	nc := store.NewCandidate{Payload: b, SensitiveFlags: c.SensitiveFlags, State: store.CandidatePending}
	if c.DefaultDiscard {
		nc.State = store.CandidateDiscarded // O13: 민감 내용은 기본 버림(승인 가능)
	}
	return nc, nil
}

// state restores a state candidate; one whose quote cannot be matched to the
// note is dropped (state_candidates.quote must be a part of the original).
func (r *restorer) state(c extract.StateCandidate) (store.NewStateCandidate, bool) {
	issues := []string{}
	quote, _, _, ok := r.quote(c.Quote, c.QuoteStart, c.QuoteEnd, &issues)
	if !ok || len(issues) > 0 {
		return store.NewStateCandidate{}, false
	}
	return store.NewStateCandidate{AxisKey: c.AxisKey, Quote: quote, QuoteKind: c.QuoteKind, StatedLevel: c.StatedLevel}, true
}
