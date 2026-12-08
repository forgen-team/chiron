package judgecheck

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is the persistence the check needs (store.SQLiteStore).
type Store interface {
	MemberToken(ctx context.Context, memberID string) (string, error)
	MemberProfile(ctx context.Context, memberID string) ([]store.AxisView, error)
	JudgeCheckMaterial(ctx context.Context, memberID string, ids []string) (store.JudgeMaterial, error)
	SaveJudgeCheck(ctx context.Context, in store.NewJudgeCheck) (string, error)
	ListJudgeChecks(ctx context.Context, memberID string) ([]store.JudgeCheck, error)
	GetJudgeCheck(ctx context.Context, memberID, checkID string) (store.JudgeCheck, error)
	JudgeFindingForCandidate(ctx context.Context, memberID, checkID, findingID string) (store.JudgeFindingSource, error)
	SlackPullMessages(ctx context.Context, pullID string) ([]store.SlackMessage, error)
	AddFindingCandidate(ctx context.Context, memberID, findingID, pullID string, payload []byte) (store.Candidate, error)
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service runs judge checks and turns their Slack quotes into candidates.
type Service struct {
	Store  Store
	Sender Sender
}

var (
	// ErrNoJudgments: the member has no active 내 판단 (to check).
	ErrNoJudgments = errors.New("judgecheck: no judgments to check")
	// ErrUnusableReply: the model answered but the reply breaks the contract.
	ErrUnusableReply = errors.New("judgecheck: unusable model reply")
)

var logf = log.Printf

// SourceKind is ai_calls.source_kind of a check.
const SourceKind = "judgment_check"

// Run checks the member's judgments (all active ones when ids is empty).
// With nothing to compare against it sends nothing and stores every judgment
// as '근거 없음'. A hold or block (*aisend.HoldError, *aisend.BlockedError)
// sent nothing and stores nothing; a model failure is stored as failed.
func (s *Service) Run(ctx context.Context, memberID string, ids []string) (CheckView, error) {
	m, err := s.Store.JudgeCheckMaterial(ctx, memberID, ids)
	if err != nil {
		return CheckView{}, err
	}
	if len(m.Judgments) == 0 {
		return CheckView{}, ErrNoJudgments
	}
	token, err := s.Store.MemberToken(ctx, memberID)
	if err != nil {
		return CheckView{}, fmt.Errorf("member token: %w", err)
	}
	b := newBatch(token, m)
	rec := b.record(memberID)
	if len(m.Evidence) == 0 && len(m.Messages) == 0 {
		rec.State, rec.Notes.NoSources = store.JudgeCheckDone, true
		return s.save(ctx, rec)
	}
	var in Input
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeJudgeCheck, MemberID: memberID, SourceKind: SourceKind, Inputs: b.inputs(),
		Build: func(p []string) (aisend.Prompt, error) {
			in = b.input(p)
			pr, err := BuildPrompt(in)
			return aisend.Prompt{System: pr.System, User: pr.User}, err
		},
	})
	if err != nil {
		return CheckView{}, s.fail(ctx, rec, err)
	}
	rec.Notes.CallID = reply.CallID
	res, err := Parse(reply.Text, reply.Prompt.User, in)
	if err != nil {
		return CheckView{}, s.fail(ctx, rec, fmt.Errorf("%w: %v", ErrUnusableReply, err))
	}
	rec.Findings = b.restore(reply, res, rec.Notes.Rejected)
	rec.State = store.JudgeCheckDone
	return s.save(ctx, rec)
}

// fail stores a failed check (model error, unusable reply) and returns cause.
// A hold or block sent nothing, so nothing is stored (like a meeting record).
func (s *Service) fail(ctx context.Context, rec store.NewJudgeCheck, cause error) error {
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	if errors.As(cause, &hold) || errors.As(cause, &blocked) {
		return cause
	}
	rec.State, rec.Notes.ErrorCode = store.JudgeCheckFailed, aisend.ErrorCode(cause)
	if errors.Is(cause, ErrUnusableReply) {
		rec.Notes.ErrorCode = "unusable_reply"
	}
	if _, err := s.Store.SaveJudgeCheck(ctx, rec); err != nil {
		logf("judgecheck: save failed check: %v", err)
	}
	return cause
}

func (s *Service) save(ctx context.Context, rec store.NewJudgeCheck) (CheckView, error) {
	id, err := s.Store.SaveJudgeCheck(ctx, rec)
	if err != nil {
		return CheckView{}, err
	}
	return s.Get(ctx, rec.MemberID, id)
}

// Get reads one check as the screen shows it.
func (s *Service) Get(ctx context.Context, memberID, checkID string) (CheckView, error) {
	c, err := s.Store.GetJudgeCheck(ctx, memberID, checkID)
	if err != nil {
		return CheckView{}, err
	}
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return CheckView{}, err
	}
	return View(c, Infos(axes)), nil
}

// Latest reads the member's newest check (nil when none) and how many there are.
func (s *Service) Latest(ctx context.Context, memberID string) (*CheckView, []store.JudgeCheck, error) {
	list, err := s.Store.ListJudgeChecks(ctx, memberID)
	if err != nil || len(list) == 0 {
		return nil, list, err
	}
	v, err := s.Get(ctx, memberID, list[0].ID)
	if err != nil {
		return nil, list, err
	}
	return &v, list, nil
}
