package slackpull

import (
	"context"
	"errors"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

// 자동 반영: 슬랙에서 뽑힌 후보는 팀장 승인 없이 근거가 된다.
// 승인과 같은 검사를 그대로 거친다 — 인용이 가져온 글에 그대로 있어야 하고(QuoteVerified),
// 성씨 붙임 확인(보류 규칙)이 끝나야 하고, '말' G2 이하만. 민감 표시·가명 되돌림이 덜 된 후보는
// 자동으로 넣지 않고 검토 대기로 둔다. 새 가설 문장(relation new)은 판단하는 말이 아니면 함께 만든다.

// AutoPending lists the pending Slack candidates of a member ("" = everyone) for AutoApply.
type AutoPending interface {
	PendingSourceCandidates(ctx context.Context, sourceKind, memberID string) ([]store.Candidate, error)
}

// AutoResult is what one AutoApply did, by member.
type AutoResult struct {
	Applied map[string]int // memberID → evidence added
	Held    int            // left for the owner (verification, joins, sensitive)
}

// AutoApply turns every eligible pending Slack candidate into evidence (auto_at).
func (s *Service) AutoApply(ctx context.Context, memberID string) (AutoResult, error) {
	res := AutoResult{Applied: map[string]int{}}
	lister, ok := s.Store.(AutoPending)
	if !ok {
		return res, nil
	}
	cands, err := lister.PendingSourceCandidates(ctx, store.SourceSlack, memberID)
	if err != nil {
		return res, err
	}
	for _, c := range cands {
		p, err := meetings.DecodePayload(c)
		if err != nil || !autoEligible(p) {
			res.Held++
			continue
		}
		if _, err := s.approve(ctx, c.SourceID, c.ID, autoApproval(p), true); err != nil {
			if !heldForOwner(err) {
				logf("slackpull: auto apply %s: %v", c.ID, err)
			}
			res.Held++
			continue
		}
		res.Applied[c.MemberID]++
	}
	return res, nil
}

// autoEligible: not sensitive, nothing left to check by hand, and the quote is the member's own text.
func autoEligible(p meetings.Payload) bool {
	return p.QuoteVerified && len(p.SensitiveFlags) == 0 && !p.SensitiveAxis && !p.DefaultDiscard && len(p.NeedsCheck) == 0
}

// autoApproval keeps every field of the candidate; a proposed new hypothesis
// comes along unless it reads as a judgment.
func autoApproval(p meetings.Payload) meetings.Approval {
	a := meetings.Approval{}
	st := strings.TrimSpace(p.ProposedStatement)
	if p.Relation == "new" && st != "" && !extract.IsJudgingText(st) {
		h := store.NewHypothesis{Statement: st, Polarity: p.Polarity}
		if sit := strings.TrimSpace(p.Situation); sit != "" {
			h.Situation = &sit
		}
		a.Hypothesis = &h
	}
	return a
}

// heldForOwner: the approval rules stopped it on purpose (stays pending for the owner).
func heldForOwner(err error) bool {
	var invalid *store.InvalidError
	return errors.Is(err, meetings.ErrJoinsUnconfirmed) || errors.Is(err, meetings.ErrQuoteNotInNote) ||
		errors.Is(err, ErrSaidOnly) || errors.As(err, &invalid)
}
