package rehearse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/store"
)

// Store is the persistence the flow needs (store.SQLiteStore).
type Store interface {
	GetRehearsal(ctx context.Context, id string) (store.Rehearsal, error)
	BranchesAllowed(ctx context.Context, id string) error
	SaveBranches(ctx context.Context, id string, snapshot []byte, branches []store.NewBranch) error
	ListBranches(ctx context.Context, id string) ([]store.RehearsalBranch, error)
	AddTurn(ctx context.Context, id string, branchID *string, speaker, text string) (store.RehearsalTurn, error)
	ListTurns(ctx context.Context, id string) ([]store.RehearsalTurn, error)
	SetRehearsalExtraction(ctx context.Context, id, state string, notes []byte) error
	MemberProfile(ctx context.Context, memberID string) ([]store.AxisView, error)
	SensitiveEvidenceIDs(ctx context.Context, memberID string) (map[string]bool, error)
	MemberToken(ctx context.Context, memberID string) (string, error)
	ListAxes(ctx context.Context) ([]store.Axis, error)
	ActiveHypotheses(ctx context.Context, memberID string) ([]store.Hypothesis, error)
	SituationTags(ctx context.Context, memberID string) ([]string, error)
	ReplaceSourceCandidates(ctx context.Context, memberID, sourceKind, sourceID string, cands []store.NewCandidate) error
	GetCandidate(ctx context.Context, id string) (store.Candidate, error)
	ApproveCandidate(ctx context.Context, candidateID string, in store.ApproveInput) (store.Candidate, error)
	DiscardCandidate(ctx context.Context, id string) (store.Candidate, error)
	UndoCandidate(ctx context.Context, id string) (store.Candidate, error)
}

// Sender is the single send entry point (aisend.Sender).
type Sender interface {
	Send(ctx context.Context, req aisend.Request) (aisend.Reply, error)
}

// Service is the rehearsal flow.
type Service struct {
	Store  Store
	Sender Sender
}

var (
	// ErrBranchNotFound: the branch is not one of this rehearsal's.
	ErrBranchNotFound = errors.New("rehearse: branch of another rehearsal")
	// ErrTurnLimit: the branch already has MaxAgentTurns agent lines.
	ErrTurnLimit = errors.New("rehearse: practice turn limit")
	// ErrNoPractice: feedback needs at least one practice line of mine.
	ErrNoPractice = errors.New("rehearse: nothing practiced yet")
)

var logf = log.Printf

// persona loads what the agent may know about the member: approved, usable
// evidence only (BuildInjection) and the member's token.
func (s *Service) persona(ctx context.Context, memberID string) (Injection, string, error) {
	axes, err := s.Store.MemberProfile(ctx, memberID)
	if err != nil {
		return Injection{}, "", err
	}
	sensitive, err := s.Store.SensitiveEvidenceIDs(ctx, memberID)
	if err != nil {
		return Injection{}, "", err
	}
	token, err := s.Store.MemberToken(ctx, memberID)
	if err != nil {
		return Injection{}, "", fmt.Errorf("member token: %w", err)
	}
	return BuildInjection(axes, sensitive), token, nil
}

// GenerateBranches makes the 3~4 branches (③). The store refuses (409)
// before anything is sent when the prediction is not locked yet or branches
// already exist ("사용자 예측이 저장되기 전에는 이 호출을 하지 않는다").
func (s *Service) GenerateBranches(ctx context.Context, id string) ([]store.RehearsalBranch, error) {
	if err := s.Store.BranchesAllowed(ctx, id); err != nil {
		return nil, err
	}
	r, err := s.Store.GetRehearsal(ctx, id)
	if err != nil {
		return nil, err
	}
	inj, token, err := s.persona(ctx, r.MemberID)
	if err != nil {
		return nil, err
	}
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposePersona, MemberID: r.MemberID, SourceKind: "rehearsal", SourceID: id,
		Inputs: append([]string{r.Situation}, inj.Texts()...),
		Build: func(p []string) (aisend.Prompt, error) {
			sys, user, err := branchesPrompt(token, inj, p)
			return aisend.Prompt{System: sys, User: user}, err
		},
	})
	if err != nil {
		return nil, err
	}
	branches, err := ParseBranches(reply.Text, inj, reply.Table)
	if err != nil {
		return nil, err
	}
	if err := s.saveBranches(ctx, id, inj, branches); err != nil {
		return nil, err
	}
	return s.Store.ListBranches(ctx, id)
}

func (s *Service) saveBranches(ctx context.Context, id string, inj Injection, branches []Branch) error {
	snapshot, err := json.Marshal(inj.Snapshot())
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	rows := make([]store.NewBranch, 0, len(branches))
	for _, b := range branches {
		basis, err := json.Marshal(b.Basis)
		if err != nil {
			return fmt.Errorf("encode basis: %w", err)
		}
		rows = append(rows, store.NewBranch{Rank: b.Rank, Summary: b.Summary, SampleReply: b.SampleReply, Basis: basis, FromUnknown: b.FromUnknown})
	}
	return s.Store.SaveBranches(ctx, id, snapshot, rows)
}

// branch finds the rehearsal's branch.
func (s *Service) branch(ctx context.Context, id, branchID string) (store.RehearsalBranch, error) {
	branches, err := s.Store.ListBranches(ctx, id)
	if err != nil {
		return store.RehearsalBranch{}, err
	}
	for _, b := range branches {
		if b.ID == branchID {
			return b, nil
		}
	}
	return store.RehearsalBranch{}, ErrBranchNotFound
}

// history is the practice so far on one branch (coach lines left out).
func history(turns []store.RehearsalTurn, branchID string) ([]Line, int) {
	out := []Line{}
	agent := 0
	for _, t := range turns {
		if t.BranchID == nil || *t.BranchID != branchID || t.Speaker == store.SpeakerCoach {
			continue
		}
		out = append(out, Line{Speaker: t.Speaker, Text: t.Text})
		if t.Speaker == store.SpeakerAgent {
			agent++
		}
	}
	return out, agent
}
