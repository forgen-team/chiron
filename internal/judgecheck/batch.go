package judgecheck

import (
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// ReasonNotRestorable drops a finding whose quote could not be mapped back to
// the owner's own text (재대조): it is never stored.
const ReasonNotRestorable Reason = "quote_not_restorable"

// batch is the raw material of one check. Raw texts go to aisend.Send in this
// order (all pseudonymized there): per judgment its statement and situation,
// then the evidence quotes, then the message texts. Refs are short names
// (j1, e1, m1) so no database id is sent.
type batch struct {
	token     string
	m         store.JudgeMaterial
	judgments []string // judgment ref → hypothesis id (by index)
}

func newBatch(token string, m store.JudgeMaterial) *batch {
	b := &batch{token: token, m: m}
	for _, h := range m.Judgments {
		b.judgments = append(b.judgments, h.ID)
	}
	return b
}

func jRef(i int) string { return fmt.Sprintf("j%d", i+1) }
func eRef(i int) string { return fmt.Sprintf("e%d", i+1) }
func mRef(i int) string { return fmt.Sprintf("m%d", i+1) }

func (b *batch) inputs() []string {
	out := []string{}
	for _, h := range b.m.Judgments {
		sit := ""
		if h.Situation != nil {
			sit = *h.Situation
		}
		out = append(out, h.Statement, sit)
	}
	for _, e := range b.m.Evidence {
		out = append(out, e.Quote)
	}
	for _, msg := range b.m.Messages {
		out = append(out, *msg.Text)
	}
	return out
}

func (b *batch) evidenceIndex(i int) int { return 2*len(b.m.Judgments) + i }
func (b *batch) messageIndex(i int) int  { return 2*len(b.m.Judgments) + len(b.m.Evidence) + i }

// input rebuilds the prompt input from the pseudonymized texts.
func (b *batch) input(p []string) Input {
	in := Input{Member: b.token, Judgments: []Judgment{}, Evidence: []Evidence{}, Messages: []Message{}}
	for i, h := range b.m.Judgments {
		j := Judgment{Ref: jRef(i), AxisKey: h.AxisKey, AxisLabel: b.m.AxisLabels[h.AxisKey], Statement: p[2*i]}
		if h.Situation != nil {
			sit := p[2*i+1]
			j.Situation = &sit
		}
		in.Judgments = append(in.Judgments, j)
	}
	for i, e := range b.m.Evidence {
		in.Evidence = append(in.Evidence, Evidence{Ref: eRef(i), AxisKey: e.AxisKey, Mode: e.Mode, Grade: e.Grade, Quote: p[b.evidenceIndex(i)]})
	}
	for i := range b.m.Messages {
		in.Messages = append(in.Messages, Message{Ref: mRef(i), Text: p[b.messageIndex(i)]})
	}
	return in
}

// record is the check row before the call: which judgments, which sources.
func (b *batch) record(memberID string) store.NewJudgeCheck {
	scope := store.JudgeScope{EvidenceIDs: []string{}, SlackMessageIDs: []string{}, SlackSince: b.m.SlackSince, SlackDays: store.JudgeSlackDays}
	for _, e := range b.m.Evidence {
		scope.EvidenceIDs = append(scope.EvidenceIDs, e.ID)
	}
	for _, msg := range b.m.Messages {
		scope.SlackMessageIDs = append(scope.SlackMessageIDs, msg.ID)
	}
	return store.NewJudgeCheck{MemberID: memberID, HypothesisIDs: append([]string{}, b.judgments...), Scope: scope,
		Notes: store.JudgeNotes{Rejected: map[string]int{}}}
}

// restore maps every validated finding back to the owner's own text and to
// the stored rows. Parse's rejections and the unrestorable ones are counted.
func (b *batch) restore(reply aisend.Reply, res Result, rejected map[string]int) []store.NewJudgeFinding {
	for _, r := range res.Rejected {
		rejected[string(r.Reason)]++
	}
	out := []store.NewJudgeFinding{}
	for _, f := range res.Findings {
		nf, ok := b.finding(reply, f)
		if !ok {
			rejected[string(ReasonNotRestorable)]++
			continue
		}
		out = append(out, nf)
	}
	return out
}

func (b *batch) finding(reply aisend.Reply, f Finding) (store.NewJudgeFinding, bool) {
	var ji, si int
	if _, err := fmt.Sscanf(f.Judgment, "j%d", &ji); err != nil || ji < 1 || ji > len(b.judgments) {
		return store.NewJudgeFinding{}, false
	}
	nf := store.NewJudgeFinding{HypothesisID: b.judgments[ji-1], Verdict: f.Verdict, SourceKind: f.Source}
	idx := -1
	if _, err := fmt.Sscanf(f.Ref[1:], "%d", &si); err == nil && si >= 1 {
		idx = b.sourceRow(&nf, f.Source, si-1)
	}
	if idx < 0 {
		return store.NewJudgeFinding{}, false
	}
	quote, ok := original(reply, b.inputs()[idx], idx, f)
	if !ok {
		return store.NewJudgeFinding{}, false
	}
	nf.Quote = quote
	if f.Reason != "" {
		r := pseudo.Restore(f.Reason, reply.Table).Text
		nf.Reason = &r
	}
	return nf, true
}

// sourceRow fills the source id of the finding and returns the input index (-1 if out of range).
func (b *batch) sourceRow(nf *store.NewJudgeFinding, source string, i int) int {
	switch {
	case source == SourceEvidence && i < len(b.m.Evidence):
		id := b.m.Evidence[i].ID
		nf.EvidenceID = &id
		return b.evidenceIndex(i)
	case source == SourceSlack && i < len(b.m.Messages):
		id := b.m.Messages[i].ID
		nf.SlackMessageID = &id
		return b.messageIndex(i)
	}
	return -1
}

// original returns the owner's own text for the quoted span: the span
// mapped through pseudo.Align, else the restored quote — either only when it
// is a part of the raw text as typed. ok is false when neither matches.
func original(reply aisend.Reply, raw string, idx int, f Finding) (string, bool) {
	if a, err := reply.Align(idx); err == nil {
		if os, oe, ok := a.Span(f.QuoteStart, f.QuoteEnd); ok {
			if q := strings.TrimSpace(a.Source[os:oe]); q != "" && strings.Contains(raw, q) {
				return q, true
			}
		}
	}
	restored := strings.TrimSpace(pseudo.Restore(f.Quote, reply.Table).Text)
	if restored != "" && strings.Contains(raw, restored) {
		return restored, true
	}
	return "", false
}
