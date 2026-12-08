package rehearse

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/store"
)

// practiceContext is what a practice or coach call reads.
type practiceContext struct {
	r       store.Rehearsal
	b       store.RehearsalBranch
	inj     Injection
	token   string
	turns   []store.RehearsalTurn
	history []Line
	agentN  int
}

func (s *Service) practiceContext(ctx context.Context, id, branchID string) (practiceContext, error) {
	var pc practiceContext
	var err error
	if pc.r, err = s.Store.GetRehearsal(ctx, id); err != nil {
		return pc, err
	}
	if pc.b, err = s.branch(ctx, id, branchID); err != nil {
		return pc, err
	}
	if pc.inj, pc.token, err = s.persona(ctx, pc.r.MemberID); err != nil {
		return pc, err
	}
	if pc.turns, err = s.Store.ListTurns(ctx, id); err != nil {
		return pc, err
	}
	pc.history, pc.agentN = history(pc.turns, branchID)
	return pc, nil
}

// Speak sends my line on the chosen branch and stores it with the agent's
// answer (④). Each turn is pseudonymized and checked again (실명을 써도
// 걸림); a held or blocked line is not stored, so it can be fixed and resent.
func (s *Service) Speak(ctx context.Context, id, branchID, line string) ([]store.RehearsalTurn, error) {
	pc, err := s.practiceContext(ctx, id, branchID)
	if err != nil {
		return nil, err
	}
	if pc.agentN >= MaxAgentTurns {
		return nil, ErrTurnLimit
	}
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposePersona, MemberID: pc.r.MemberID, SourceKind: "rehearsal", SourceID: id,
		Inputs: practiceTexts(pc.r, pc.b, pc.inj, pc.history, line),
		Build: func(p []string) (aisend.Prompt, error) {
			sys, user, err := practicePrompt(pc.token, pc.inj, pc.history, p)
			return aisend.Prompt{System: sys, User: user}, err
		},
	})
	if err != nil {
		return nil, err
	}
	answer, err := ParsePractice(reply.Text, reply.Table)
	if err != nil {
		return nil, err
	}
	if _, err := s.Store.AddTurn(ctx, id, &branchID, store.SpeakerMe, line); err != nil {
		return nil, err
	}
	if _, err := s.Store.AddTurn(ctx, id, &branchID, store.SpeakerAgent, answer); err != nil {
		return nil, err
	}
	return s.Store.ListTurns(ctx, id)
}

// Feedback is the structured feedback on one branch (피드백): the rule
// counts and 1~2 AI comments tied to the branch basis, stored as a coach line.
func (s *Service) Feedback(ctx context.Context, id, branchID string) (Rules, []store.RehearsalTurn, error) {
	pc, err := s.practiceContext(ctx, id, branchID)
	if err != nil {
		return Rules{}, nil, err
	}
	rules := FeedbackRules(pc.turns, branchID, pc.inj)
	if rules.MyLines == 0 {
		return rules, nil, ErrNoPractice
	}
	basis := basisStatements(pc.b, pc.inj)
	reply, err := s.Sender.Send(ctx, aisend.Request{
		Purpose: aisend.PurposeCoach, MemberID: pc.r.MemberID, SourceKind: "rehearsal", SourceID: id,
		Inputs: coachTexts(pc.b.Summary, pc.b.SampleReply, basis, pc.history),
		Build: func(p []string) (aisend.Prompt, error) {
			sys, user, err := coachPrompt(pc.token, len(basis), pc.history, p)
			return aisend.Prompt{System: sys, User: user}, err
		},
	})
	if err != nil {
		return rules, nil, err
	}
	comments, err := ParseCoach(reply.Text, reply.Table)
	if err != nil {
		return rules, nil, err
	}
	if _, err := s.Store.AddTurn(ctx, id, &branchID, store.SpeakerCoach, CoachText(comments)); err != nil {
		return rules, nil, err
	}
	turns, err := s.Store.ListTurns(ctx, id)
	return rules, turns, err
}

// basisStatements are the hypothesis sentences a branch leans on (still injected).
func basisStatements(b store.RehearsalBranch, inj Injection) []string {
	var basis []Basis
	if err := json.Unmarshal(b.Basis, &basis); err != nil {
		logf("rehearse: decode basis %s: %v", b.ID, err)
		return []string{}
	}
	out := []string{}
	for _, x := range basis {
		if _, h, ok := inj.hypothesis(x.HypothesisID); ok {
			out = append(out, h.Statement)
		}
	}
	return out
}

// RulesFor computes the feedback rule counts of every branch for the screen,
// without a model call.
func (s *Service) RulesFor(ctx context.Context, memberID string, branches []store.RehearsalBranch, turns []store.RehearsalTurn) (map[string]Rules, error) {
	inj, _, err := s.persona(ctx, memberID)
	if err != nil {
		return nil, fmt.Errorf("persona: %w", err)
	}
	out := map[string]Rules{}
	for _, b := range branches {
		out[b.ID] = FeedbackRules(turns, b.ID, inj)
	}
	return out, nil
}
