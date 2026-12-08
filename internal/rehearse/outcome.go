package rehearse

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

var (
	// ErrNoOutcome: the actual reaction is not recorded yet.
	ErrNoOutcome = errors.New("rehearse: no actual reaction recorded")
	// ErrNotRehearsalCandidate: the candidate is not from this rehearsal's result.
	ErrNotRehearsalCandidate = errors.New("rehearse: candidate of another source")
)

// ExtractOutcome sends the actual reaction through the meeting extraction
// contract and queues the candidates as G1 behaviour observations
// (보정 행동 1: 실제 결과는 G1 근거 후보로 추출 흐름에 들어간다). Only
// approved candidates become evidence, as with meetings.
func (s *Service) ExtractOutcome(ctx context.Context, id string) (meetings.Notes, error) {
	r, err := s.Store.GetRehearsal(ctx, id)
	if err != nil {
		return meetings.Notes{}, err
	}
	source := strings.TrimSpace(deref(r.ActualReaction))
	if r.OutcomeAt == nil || source == "" {
		return meetings.Notes{}, ErrNoOutcome
	}
	in, hyps, err := s.extractInput(ctx, r.MemberID)
	if err != nil {
		return meetings.Notes{}, err
	}
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeExtract, MemberID: r.MemberID, SourceKind: store.SourceRehearsalOutcome, SourceID: id,
		Inputs: append([]string{source}, extractTexts(hyps, in.SituationTags)...),
		Build: func(p []string) (aisend.Prompt, error) {
			in = withExtractTexts(in, hyps, p)
			pr, err := extract.BuildPrompt(in, extract.Templates{})
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		if h, ok := meetings.HoldOf(err); ok {
			s.holdExtraction(ctx, r, h)
		} else {
			s.failExtraction(ctx, id, aisend.ErrorCode(err))
		}
		return meetings.Notes{}, err
	}
	return s.saveExtraction(ctx, r, source, hyps, in, reply)
}

func (s *Service) saveExtraction(ctx context.Context, r store.Rehearsal, source string, hyps []store.Hypothesis, in extract.Input, reply aisend.Reply) (meetings.Notes, error) {
	res, err := extract.Parse(reply.Text, reply.Prompt.User, in)
	if err != nil {
		s.failExtraction(ctx, r.ID, "unusable_reply")
		return meetings.Notes{}, fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	for i := range res.Candidates {
		res.Candidates[i].Mode, res.Candidates[i].Grade = extract.ModeDid, extract.GradeG1
	}
	cands, err := meetings.RestoreCandidates(source, hyps, reply, res)
	if err != nil {
		return meetings.Notes{}, err
	}
	notes := meetings.Notes{CallID: reply.CallID, Joined: meetings.JoinedOf(reply), Rejected: map[string]int{}, UnansweredAxes: []string{}}
	for _, rj := range res.Rejected {
		notes.Rejected[string(rj.Reason)]++
	}
	if err := s.Store.ReplaceSourceCandidates(ctx, r.MemberID, store.SourceRehearsalOutcome, r.ID, cands); err != nil {
		return notes, err
	}
	return notes, s.Store.SetRehearsalExtraction(ctx, r.ID, store.ExtractionDone, meetings.EncodeNotes(notes))
}

// holdExtraction records a send refusal (meetings.Notes.Hold) and keeps the
// extraction state, as the meeting flow does — the screen shows it after a reload.
func (s *Service) holdExtraction(ctx context.Context, r store.Rehearsal, h *meetings.Hold) {
	state := deref(r.ExtractionState)
	if state == "" {
		state = store.ExtractionNone
	}
	if err := s.Store.SetRehearsalExtraction(ctx, r.ID, state, meetings.WithHold(r.ExtractionNotes, h)); err != nil {
		logf("rehearse: mark extraction held: %v", err)
	}
}

func (s *Service) failExtraction(ctx context.Context, id, code string) {
	if err := s.Store.SetRehearsalExtraction(ctx, id, store.ExtractionFailed, meetings.EncodeNotes(meetings.Notes{ErrorCode: code})); err != nil {
		logf("rehearse: mark extraction failed: %v", err)
	}
}

func (s *Service) extractInput(ctx context.Context, memberID string) (extract.Input, []store.Hypothesis, error) {
	token, err := s.Store.MemberToken(ctx, memberID)
	if err != nil {
		return extract.Input{}, nil, fmt.Errorf("member token: %w", err)
	}
	axes, err := s.Store.ListAxes(ctx)
	if err != nil {
		return extract.Input{}, nil, err
	}
	in := extract.Input{Member: token, AskedItems: []extract.AskedItem{}, ActiveHypotheses: []extract.Hypothesis{}}
	for _, a := range axes {
		in.Axes = append(in.Axes, extract.Axis{Key: a.Key, Label: a.Label, Description: a.Description, Kind: a.Kind, Sensitive: a.Sensitive})
	}
	hyps, err := s.Store.ActiveHypotheses(ctx, memberID)
	if err != nil {
		return in, nil, err
	}
	if in.SituationTags, err = s.Store.SituationTags(ctx, memberID); err != nil {
		return in, nil, err
	}
	return in, hyps, nil
}

// extractTexts: each hypothesis statement and situation, then the tags (after the source).
func extractTexts(hyps []store.Hypothesis, tags []string) []string {
	out := []string{}
	for _, h := range hyps {
		out = append(out, h.Statement, deref(h.Situation))
	}
	return append(out, tags...)
}

func withExtractTexts(in extract.Input, hyps []store.Hypothesis, p []string) extract.Input {
	in.Note = p[0]
	in.ActiveHypotheses = []extract.Hypothesis{}
	i := 1
	for _, h := range hyps {
		eh := extract.Hypothesis{ID: h.ID, AxisKey: h.AxisKey, Statement: p[i], Polarity: h.Polarity}
		if h.Situation != nil {
			sit := p[i+1]
			eh.Situation = &sit
		}
		in.ActiveHypotheses = append(in.ActiveHypotheses, eh)
		i += 2
	}
	in.SituationTags = append([]string{}, p[i:]...)
	return in
}

// Approve turns a result candidate into evidence; the quote must be a part of
// the actual reaction as written, observed on the day it was recorded.
func (s *Service) Approve(ctx context.Context, id, candidateID string, a meetings.Approval) (store.Candidate, error) {
	r, c, p, err := s.candidate(ctx, id, candidateID)
	if err != nil {
		return store.Candidate{}, err
	}
	notes, err := meetings.DecodeNotes(r.ExtractionNotes)
	if err != nil {
		return store.Candidate{}, fmt.Errorf("decode notes: %w", err)
	}
	if len(notes.Joined) > 0 && !notes.JoinedAck {
		return store.Candidate{}, meetings.ErrJoinsUnconfirmed
	}
	in, err := meetings.ApproveInputFor(store.SourceRehearsalOutcome, r.ID, deref(r.OutcomeAt), deref(r.ActualReaction), p, a)
	if err != nil {
		return store.Candidate{}, err
	}
	return s.Store.ApproveCandidate(ctx, c.ID, in)
}

// Discard marks a result candidate 버림.
func (s *Service) Discard(ctx context.Context, id, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, id, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.DiscardCandidate(ctx, candidateID)
}

// Undo puts a result candidate back to 검토 전.
func (s *Service) Undo(ctx context.Context, id, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, id, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.UndoCandidate(ctx, candidateID)
}

func (s *Service) candidate(ctx context.Context, id, candidateID string) (store.Rehearsal, store.Candidate, meetings.Payload, error) {
	r, err := s.Store.GetRehearsal(ctx, id)
	if err != nil {
		return r, store.Candidate{}, meetings.Payload{}, err
	}
	c, err := s.Store.GetCandidate(ctx, candidateID)
	if err != nil {
		return r, c, meetings.Payload{}, err
	}
	if c.SourceKind != store.SourceRehearsalOutcome || c.SourceID != id {
		return r, c, meetings.Payload{}, ErrNotRehearsalCandidate
	}
	p, err := meetings.DecodePayload(c)
	if err != nil {
		return r, c, p, fmt.Errorf("decode candidate: %w", err)
	}
	return r, c, p, nil
}

// ConfirmJoins records that the owner checked the surname-joined spellings.
func (s *Service) ConfirmJoins(ctx context.Context, id string) error {
	r, err := s.Store.GetRehearsal(ctx, id)
	if err != nil {
		return err
	}
	n, err := meetings.DecodeNotes(r.ExtractionNotes)
	if err != nil {
		return fmt.Errorf("decode notes: %w", err)
	}
	n.JoinedAck = true
	return s.Store.SetRehearsalExtraction(ctx, id, deref(r.ExtractionState), meetings.EncodeNotes(n))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
