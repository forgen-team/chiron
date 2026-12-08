package slackpull

import (
	"context"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

// Origin is where a candidate's quote was said: '슬랙 #채널 · 날짜 · 원문 링크'.
type Origin struct {
	Channel   string `json:"channel"`
	PostedAt  string `json:"postedAt"`
	Permalink string `json:"permalink"`
}

// OriginOf finds the message that holds quote (nil when the quote spans
// messages or the texts are gone).
func OriginOf(msgs []store.SlackMessage, quote string) *Origin {
	quote = strings.TrimSpace(quote)
	if quote == "" {
		return nil
	}
	for _, m := range msgs {
		if m.Text != nil && strings.Contains(*m.Text, quote) {
			return &Origin{Channel: m.Channel, PostedAt: m.PostedAt, Permalink: m.Permalink}
		}
	}
	return nil
}

// Approve turns a pull's candidate into evidence: the quote must be a part of
// the messages as pulled, the evidence stays '말' G2 이하, and it is
// dated on the day the message was posted.
func (s *Service) Approve(ctx context.Context, pullID, candidateID string, a meetings.Approval) (store.Candidate, error) {
	return s.approve(ctx, pullID, candidateID, a, false)
}

// approve is Approve; auto marks evidence that came in without the owner (자동 반영, 028).
func (s *Service) approve(ctx context.Context, pullID, candidateID string, a meetings.Approval, auto bool) (store.Candidate, error) {
	if (a.Grade != nil && *a.Grade == extract.GradeG1) || (a.Mode != nil && *a.Mode != extract.ModeSaid) {
		return store.Candidate{}, ErrSaidOnly
	}
	p, c, payload, err := s.candidate(ctx, pullID, candidateID)
	if err != nil {
		return store.Candidate{}, err
	}
	notes, err := meetings.DecodeNotes(p.ExtractionNotes)
	if err != nil {
		return store.Candidate{}, fmt.Errorf("decode notes: %w", err)
	}
	// 성씨 붙임 확인: 팀장이 직접 승인할 때만 먼저 확인받는다. 자동 반영은 기다리지 않는다(설계 결정 15·19) —
	// 이미 가명으로 바뀐 글이라 새는 것은 늘지 않고, 다른 사람이면 근거 후보 화면 알림을 보고 빼기로 고친다.
	if !auto && len(notes.Joined) > 0 && !notes.JoinedAck {
		return store.Candidate{}, meetings.ErrJoinsUnconfirmed
	}
	msgs, err := s.Store.SlackPullMessages(ctx, pullID)
	if err != nil {
		return store.Candidate{}, err
	}
	quote := payload.Quote
	if a.Quote != nil {
		quote = *a.Quote
	}
	observed := p.StartedAt
	if o := OriginOf(msgs, quote); o != nil {
		observed = o.PostedAt
	}
	in, err := meetings.ApproveInputFor(store.SourceSlack, pullID, observed, SourceText(msgs), payload, a)
	if err != nil {
		return store.Candidate{}, err
	}
	if in.Evidence.Mode != extract.ModeSaid || in.Evidence.Grade == extract.GradeG1 {
		return store.Candidate{}, ErrSaidOnly
	}
	in.Auto = auto
	return s.Store.ApproveCandidate(ctx, c.ID, in)
}

// Discard marks a pull's candidate 버림.
func (s *Service) Discard(ctx context.Context, pullID, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, pullID, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.DiscardCandidate(ctx, candidateID)
}

// Undo puts a pull's candidate back to 검토 전.
func (s *Service) Undo(ctx context.Context, pullID, candidateID string) (store.Candidate, error) {
	if _, _, _, err := s.candidate(ctx, pullID, candidateID); err != nil {
		return store.Candidate{}, err
	}
	return s.Store.UndoCandidate(ctx, candidateID)
}

// ConfirmJoins records that the owner checked the surname-joined spellings.
func (s *Service) ConfirmJoins(ctx context.Context, pullID string) error {
	p, err := s.Store.GetSlackPull(ctx, pullID)
	if err != nil {
		return err
	}
	n, err := meetings.DecodeNotes(p.ExtractionNotes)
	if err != nil {
		return fmt.Errorf("decode notes: %w", err)
	}
	n.JoinedAck = true
	if err := s.Store.SetSlackPullExtraction(ctx, pullID, deref(p.ExtractionState), meetings.EncodeNotes(n)); err != nil {
		return err
	}
	// 확인이 끝나 보류가 풀렸다 — 그 팀원의 기다리던 후보를 바로 자동 반영한다(다음 재시작까지 미루지 않음).
	if s.Auto {
		s.autoAfter(ctx, p.MemberID)
	}
	return nil
}

func (s *Service) candidate(ctx context.Context, pullID, candidateID string) (store.SlackPull, store.Candidate, meetings.Payload, error) {
	p, err := s.Store.GetSlackPull(ctx, pullID)
	if err != nil {
		return p, store.Candidate{}, meetings.Payload{}, err
	}
	c, err := s.Store.GetCandidate(ctx, candidateID)
	if err != nil {
		return p, c, meetings.Payload{}, err
	}
	if c.SourceKind != store.SourceSlack || c.SourceID != pullID {
		return p, c, meetings.Payload{}, ErrNotPullCandidate
	}
	payload, err := meetings.DecodePayload(c)
	if err != nil {
		return p, c, payload, fmt.Errorf("decode candidate: %w", err)
	}
	return p, c, payload, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
