package store

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

// traitInputs fills the trait-axis parts of the input from approved evidence
// and the member's hypotheses: conflict periods (conflict_rise), stress_signs
// evidence (stress_new) and the member's own signs ("나의 신호").
func traitInputs(ctx context.Context, q queryer, memberID string, now time.Time, in *signals.MemberInput) error {
	hyps, err := listHypotheses(ctx, q, memberID)
	if err != nil {
		return err
	}
	evidence, err := listEvidence(ctx, q, `WHERE e.member_id = ?`, memberID)
	if err != nil {
		return err
	}
	overrides, err := loadGradeOverrides(ctx, q, memberID)
	if err != nil {
		return err
	}
	results, err := recordConflicts(ctx, q, memberID, hyps, evidence, overrides, now)
	if err != nil {
		return err
	}
	if in.Conflicts, err = conflictSpans(ctx, q, memberID, results, evidence); err != nil {
		return err
	}
	in.Evidence = stressEvidence(evidence)
	in.OwnSigns = ownSigns(hyps, evidence)
	return nil
}

// recordConflicts recomputes every active hypothesis (as of now) and
// records entering/leaving '충돌' in conflict_history.
func recordConflicts(ctx context.Context, q queryer, memberID string, hyps []Hypothesis, evidence []Evidence,
	overrides GradeOverrides, now time.Time) (map[string]persona.Result, error) {
	if err := closeRetiredConflicts(ctx, q, memberID, now); err != nil {
		return nil, err
	}
	out := map[string]persona.Result{}
	links := map[string]map[string][]persona.Link{}
	for _, h := range hyps {
		if links[h.AxisKey] == nil {
			byHyp, err := linksFor(evidence, h.AxisKey)
			if err != nil {
				return nil, err
			}
			links[h.AxisKey] = byHyp
		}
		p := persona.DefaultParams().WithGradeWeights(overrides[h.AxisKey])
		r := persona.Confidence(deref(h.Situation), links[h.AxisKey][h.ID], now, p)
		if err := syncConflictHistory(ctx, q, h.ID, r.Level == persona.Conflict, now); err != nil {
			return nil, err
		}
		out[h.ID] = r
	}
	return out, nil
}

// conflictSpans turns every recorded period (retired hypotheses included,
// for the "30일 전" count) into signals.ConflictSpan with the newest quote on
// each side.
func conflictSpans(ctx context.Context, q queryer, memberID string, results map[string]persona.Result, evidence []Evidence) ([]signals.ConflictSpan, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, axis_key, statement, conflict_history FROM hypotheses
		WHERE member_id = ? AND conflict_history != '[]' ORDER BY created_at, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list conflict history: %w", err)
	}
	defer rows.Close()
	var out []signals.ConflictSpan
	for rows.Next() {
		var id, axis, statement, raw string
		if err := rows.Scan(&id, &axis, &statement, &raw); err != nil {
			return nil, fmt.Errorf("scan conflict history: %w", err)
		}
		periods, err := parseConflictHistory(raw)
		if err != nil {
			return nil, err
		}
		support, contra := newestQuotes(evidence, id)
		for _, p := range periods {
			out = append(out, signals.ConflictSpan{HypothesisID: id, AxisKey: axis, Statement: statement,
				SayDo: results[id].SaidDidConflict, Since: parseStoredTime(p.Since), Until: optTime(p.Until),
				SupportQuote: support, ContradictQuote: contra})
		}
	}
	return out, rows.Err()
}

// newestQuotes returns the newest non-excluded supporting and contradicting
// quotes linked to the hypothesis (evidence is newest first).
func newestQuotes(evidence []Evidence, hypothesisID string) (support, contra string) {
	for _, e := range evidence {
		if e.ExcludedAt != nil {
			continue
		}
		for _, l := range e.Links {
			if l.HypothesisID != hypothesisID {
				continue
			}
			if l.Stance == string(persona.Support) && support == "" {
				support = e.Quote
			}
			if l.Stance == string(persona.Contradict) && contra == "" {
				contra = e.Quote
			}
		}
	}
	return support, contra
}

// stressEvidence: approved stress_signs evidence; ApprovedAt is created_at
// (rows enter the evidence table only on approval).
func stressEvidence(evidence []Evidence) []signals.Evidence {
	var out []signals.Evidence
	for _, e := range evidence {
		if e.AxisKey != signals.AxisStressSigns {
			continue
		}
		out = append(out, signals.Evidence{ID: e.ID, AxisKey: e.AxisKey, Grade: e.Grade, Quote: e.Quote,
			Situation: deref(e.Situation), Behavior: deref(e.Behavior), ObservedAt: parseStoredTime(e.ObservedAt),
			ApprovedAt: parseStoredTime(e.CreatedAt), Excluded: e.ExcludedAt != nil})
	}
	return out
}

// ownSigns: stress_signs hypotheses backed by the member's own words about
// themselves — a supporting, non-excluded G4 (선호·자기 말) evidence.
func ownSigns(hyps []Hypothesis, evidence []Evidence) []signals.OwnSign {
	var out []signals.OwnSign
	for _, h := range hyps {
		if h.AxisKey != signals.AxisStressSigns {
			continue
		}
		if e, ok := ownWords(evidence, h.ID); ok {
			out = append(out, signals.OwnSign{HypothesisID: h.ID, Statement: h.Statement,
				Situation: deref(h.Situation), Behavior: deref(e.Behavior)})
		}
	}
	return out
}

func ownWords(evidence []Evidence, hypothesisID string) (Evidence, bool) {
	for _, e := range evidence {
		if e.ExcludedAt != nil || e.Grade != string(persona.G4) {
			continue
		}
		for _, l := range e.Links {
			if l.HypothesisID == hypothesisID && l.Stance == string(persona.Support) {
				return e, true
			}
		}
	}
	return Evidence{}, false
}

// signalStateChecks reads the user's state checks. Rows go through
// signals.NewStateCheck; Effective (inside signals) then drops excluded and
// superseded ones. state_candidates is not read.
func signalStateChecks(ctx context.Context, q queryer, memberID string) ([]signals.StateCheck, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, member_id, axis_key, observed_at, level, basis_note, basis_mode,
		candidate_id, supersedes_id, override_reason, excluded_at, created_at
		FROM state_checks WHERE member_id = ? ORDER BY observed_at, created_at, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal state checks: %w", err)
	}
	defer rows.Close()
	var out []signals.StateCheck
	for rows.Next() {
		var r signals.StateCheckRecord
		var axis, observed, mode, created string
		var level *int
		var candidate, supersedes, reason, excluded *string
		if err := rows.Scan(&r.ID, &r.MemberID, &axis, &observed, &level, &r.BasisNote, &mode,
			&candidate, &supersedes, &reason, &excluded, &created); err != nil {
			return nil, fmt.Errorf("scan state check: %w", err)
		}
		r.Axis, r.ObservedAt, r.BasisMode, r.CreatedAt = signals.StateAxis(axis), parseStoredTime(observed), signals.Mode(mode), parseStoredTime(created)
		r.CandidateID, r.SupersedesID, r.OverrideReason, r.Excluded = deref(candidate), deref(supersedes), deref(reason), excluded != nil
		if level != nil {
			r.Level = signals.Level(*level)
		}
		c, err := signals.NewStateCheck(r)
		if err != nil {
			// A row the write path should have refused; leave it out of the rules, keep the rest working.
			log.Printf("state check %s left out of signals: %v", r.ID, err)
			continue
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func signalInterventions(ctx context.Context, q queryer, memberID string) ([]signals.Intervention, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, summary, started_on, ended_on FROM interventions
		WHERE member_id = ? ORDER BY started_on, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal interventions: %w", err)
	}
	defer rows.Close()
	var out []signals.Intervention
	for rows.Next() {
		var iv signals.Intervention
		var started string
		var ended *string
		if err := rows.Scan(&iv.ID, &iv.Summary, &started, &ended); err != nil {
			return nil, fmt.Errorf("scan intervention: %w", err)
		}
		iv.StartedOn, iv.EndedOn = parseStoredTime(started), optTime(ended)
		out = append(out, iv)
	}
	return out, rows.Err()
}

// signalAcks: "확인함"/"다룸" the user pressed on a signal (signals.acked_at).
func signalAcks(ctx context.Context, q queryer, memberID string) ([]signals.Ack, error) {
	rows, err := q.QueryContext(ctx, `SELECT rule_key, acked_at FROM signals WHERE member_id = ? AND acked_at IS NOT NULL`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal acks: %w", err)
	}
	defer rows.Close()
	var out []signals.Ack
	for rows.Next() {
		var rule, at string
		if err := rows.Scan(&rule, &at); err != nil {
			return nil, fmt.Errorf("scan signal ack: %w", err)
		}
		out = append(out, signals.Ack{Rule: signals.RuleKey(rule), At: parseStoredTime(at)})
	}
	return out, rows.Err()
}
