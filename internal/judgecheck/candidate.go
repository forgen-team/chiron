package judgecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

var (
	// ErrNotSlackFinding: only Slack quotes become candidates — an evidence
	// quote is evidence already.
	ErrNotSlackFinding = errors.New("judgecheck: only a Slack quote can become a candidate")
	// ErrQuoteGone: the message text was removed (retention) or no longer holds the quote.
	ErrQuoteGone = errors.New("judgecheck: the Slack text is gone")
	// ErrJudgmentRetired: the judgment is not active, so evidence cannot be linked to it.
	ErrJudgmentRetired = errors.New("judgecheck: the judgment is retired")
)

// CandidateGrade is the grade a Slack quote is queued with: the Slack cap
// (말 G2 이하) [추정: 판단 점검은 근거의 종류를 정하지 않으므로 상한값으로 두고,
// 승인 화면에서 G3~G5 로 낮출 수 있다].
const CandidateGrade = extract.GradeG2

// AddCandidate queues a Slack quote of a check as an evidence candidate linked
// to the judgment (support or contradict, as found). It goes through the usual
// Slack approval: nothing is evidence until the owner approves it there.
func (s *Service) AddCandidate(ctx context.Context, memberID, checkID, findingID string) (store.Candidate, error) {
	src, err := s.Store.JudgeFindingForCandidate(ctx, memberID, checkID, findingID)
	if err != nil {
		return store.Candidate{}, err
	}
	f := src.Finding
	if f.SourceKind != SourceSlack || src.PullID == "" {
		return store.Candidate{}, ErrNotSlackFinding
	}
	if src.Hypothesis.Status != "active" {
		return store.Candidate{}, ErrJudgmentRetired
	}
	if src.Text == nil || f.Quote == "" || !strings.Contains(*src.Text, f.Quote) {
		return store.Candidate{}, ErrQuoteGone
	}
	msgs, err := s.Store.SlackPullMessages(ctx, src.PullID)
	if err != nil {
		return store.Candidate{}, err
	}
	payload, err := candidatePayload(slackpull.SourceText(msgs), src)
	if err != nil {
		return store.Candidate{}, err
	}
	return s.Store.AddFindingCandidate(ctx, memberID, findingID, src.PullID, payload)
}

// candidatePayload is the Slack candidate (meetings.Payload, the shape every
// approval reads): '말' G2, the quote as a part of the pull's text, linked to
// the judgment with the stance the check found.
func candidatePayload(source string, src store.JudgeFindingSource) ([]byte, error) {
	f, h := src.Finding, src.Hypothesis
	start := strings.Index(source, f.Quote)
	if start < 0 {
		return nil, ErrQuoteGone
	}
	relation, polarity := extract.RelationSupport, h.Polarity
	if f.Verdict == VerdictContradicts {
		relation, polarity = extract.RelationContradict, opposite(h.Polarity)
	}
	p := meetings.Payload{
		AxisKey: h.AxisKey, Mode: extract.ModeSaid, Grade: CandidateGrade,
		Quote: f.Quote, QuoteVerified: true, QuoteStart: start, QuoteEnd: start + len(f.Quote),
		Relation: relation, Polarity: polarity, HypothesisID: h.ID, HypothesisStatement: h.Statement,
		SensitiveFlags: []string{}, Adjusted: []extract.Adjustment{}, NeedsCheck: []string{}, FromCheck: f.ID,
	}
	if h.Situation != nil {
		p.Situation = *h.Situation
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("encode candidate: %w", err)
	}
	return b, nil
}

// opposite is the polarity a quote against the judgment most likely has
// [추정: 주의할 점 판단에 어긋나는 글은 강점 쪽, 강점 판단에 어긋나는 글은 주의할 점 쪽 —
// 승인할 때 고칠 수 있다].
func opposite(p string) string {
	if p == store.PolarityCaution {
		return store.PolarityStrength
	}
	return store.PolarityCaution
}
