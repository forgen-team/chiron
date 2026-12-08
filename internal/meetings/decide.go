package meetings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/store"
)

// Approval is a validated 승인 / 고쳐서 승인 request. Nil fields keep the
// candidate's value. Hypothesis is the confirmed sentence for a "new"
// relation (새 가설은 사용자가 문장을 확인해야 생긴다); nil = no hypothesis.
type Approval struct {
	Edited    bool
	Quote     *string
	Grade     *string
	Mode      *string
	Situation *string
	Behavior  *string
	// Polarity: 강점/주의할 점을 고쳐서 승인(nil = 후보 값).
	Polarity *string
	// AxisKey: 고쳐서 승인에서 성향 축을 바꿈(nil = 후보 값). AI 는 6축에 딱 맞지 않는 행동을
	// 가장 가까운 축에 붙이므로 사람이 고칠 수 있어야 한다. 기존 가설과 이어진
	// 후보(support·contradict)는 그 가설의 축을 따라야 해서 바꿀 수 없다.
	AxisKey    *string
	Hypothesis *store.NewHypothesis
}

// Approve turns the candidate into evidence (one transaction in the store,
// which also refreshes the axis confidence).
func (s *Service) Approve(ctx context.Context, meetingID, candidateID string, a Approval) (store.Candidate, error) {
	m, c, p, err := s.candidate(ctx, meetingID, candidateID)
	if err != nil {
		return store.Candidate{}, err
	}
	notes, err := DecodeNotes(m.ExtractionNotes)
	if err != nil {
		return store.Candidate{}, fmt.Errorf("decode notes: %w", err)
	}
	if len(notes.Joined) > 0 && !notes.JoinedAck {
		return store.Candidate{}, ErrJoinsUnconfirmed
	}
	items, err := s.Store.ListMeetingItems(ctx, meetingID)
	if err != nil {
		return store.Candidate{}, err
	}
	in, err := approveInput(m, SourceText(m, items), p, a)
	if err != nil {
		return store.Candidate{}, err
	}
	return s.Store.ApproveCandidate(ctx, c.ID, in)
}

func approveInput(m store.Meeting, source string, p Payload, a Approval) (store.ApproveInput, error) {
	return ApproveInputFor(store.SourceMeeting, m.ID, observedAt(m), source, p, a)
}

// ApproveInputFor validates an approval of a candidate taken from source (the
// owner's own text): the quote must be a part of it.
func ApproveInputFor(sourceKind, sourceID, observed, source string, p Payload, a Approval) (store.ApproveInput, error) {
	quote := p.Quote
	if a.Quote != nil {
		quote = *a.Quote
	}
	quote = strings.TrimSpace(quote)
	// only a part of what the owner wrote (note or answer notes) can become evidence.
	if quote == "" || !strings.Contains(source, quote) || (!p.QuoteVerified && a.Quote == nil) {
		return store.ApproveInput{}, ErrQuoteNotInNote
	}
	axisKey := pick(a.AxisKey, p.AxisKey)
	if axisKey != p.AxisKey && p.Relation != "new" {
		return store.ApproveInput{}, store.Invalid("candidate.linked_axis_fixed")
	}
	ev := store.NewEvidence{
		AxisKey: axisKey, SourceKind: sourceKind, ObservedAt: observed,
		Mode: pick(a.Mode, p.Mode), Grade: pick(a.Grade, p.Grade), Quote: quote,
		Situation: optional(pick(a.Situation, p.Situation)), Behavior: optional(pick(a.Behavior, p.Behavior)),
		Polarity: pick(a.Polarity, p.Polarity),
		// 해명이 붙은 후보는 고쳐서 주의할 점으로 승인해도 '사정 있음 — 확인 필요'로 들어간다(store 가 강점이면 무시).
		Explained: p.Explained,
	}
	switch p.Relation {
	case "support", "contradict":
		ev.Links = []store.EvidenceLink{{HypothesisID: p.HypothesisID, Stance: p.Relation}}
	}
	if a.Hypothesis != nil {
		if len(p.SensitiveFlags) > 0 {
			// 지시 5: 민감 내용으로 가설을 만들지 않는다.
			return store.ApproveInput{}, store.Invalid("candidate.sensitive_no_hypothesis")
		}
		ev.NewHypothesis, ev.NewHypothesisStance = a.Hypothesis, "support"
	}
	in := store.ApproveInput{Evidence: ev, SourceKind: sourceKind, SourceID: sourceID, Edited: a.Edited || quote != p.Quote || axisKey != p.AxisKey}
	if p.ScenarioID != "" {
		in.ScenarioID = &p.ScenarioID
	}
	return in, nil
}

// observedAt is the day the meeting happened (evidence.observed_at: 일어난 날).
func observedAt(m store.Meeting) string {
	if m.HeldAt != nil && *m.HeldAt != "" {
		return *m.HeldAt
	}
	return m.CreatedAt
}

func pick(override *string, current string) string {
	if override != nil {
		return strings.TrimSpace(*override)
	}
	return current
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Discard marks the candidate 버림 (an approval is undone first).
func (s *Service) Discard(ctx context.Context, meetingID, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, meetingID, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.DiscardCandidate(ctx, candidateID)
}

// Undo puts the candidate back to 검토 전 (되돌리기).
func (s *Service) Undo(ctx context.Context, meetingID, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, meetingID, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.UndoCandidate(ctx, candidateID)
}

func (s *Service) candidate(ctx context.Context, meetingID, candidateID string) (store.Meeting, store.Candidate, Payload, error) {
	m, err := s.Store.GetMeeting(ctx, meetingID)
	if err != nil {
		return m, store.Candidate{}, Payload{}, err
	}
	c, err := s.Store.GetCandidate(ctx, candidateID)
	if err != nil {
		return m, c, Payload{}, err
	}
	if c.SourceKind != "meeting" || c.SourceID != meetingID {
		return m, c, Payload{}, ErrNotMeetingCandidate
	}
	var p Payload
	if err := json.Unmarshal(c.Payload, &p); err != nil {
		return m, c, p, fmt.Errorf("decode candidate: %w", err)
	}
	return m, c, p, nil
}

// ConfirmJoins records that the owner checked the surname-joined spellings.
func (s *Service) ConfirmJoins(ctx context.Context, meetingID string) (Notes, error) {
	m, err := s.Store.GetMeeting(ctx, meetingID)
	if err != nil {
		return Notes{}, err
	}
	n, err := DecodeNotes(m.ExtractionNotes)
	if err != nil {
		return n, fmt.Errorf("decode notes: %w", err)
	}
	n.JoinedAck = true
	return n, s.Store.SetMeetingExtraction(ctx, meetingID, deref(m.ExtractionState), encodeNotes(n))
}
