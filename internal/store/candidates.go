package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Candidate is one evidence_candidates row (AI 추출 후보, 승인 전 대기열).
// Payload is the validated, restored candidate (shape owned by internal/meetings).
type Candidate struct {
	ID             string          `json:"id"`
	MemberID       string          `json:"memberId"`
	SourceKind     string          `json:"sourceKind"`
	SourceID       string          `json:"sourceId"`
	Payload        json.RawMessage `json:"payload"`
	SensitiveFlags []string        `json:"sensitiveFlags"`
	State          string          `json:"state"`
	DecidedAt      *string         `json:"decidedAt"`
	Decision       *Decision       `json:"decision"`
	CreatedAt      string          `json:"createdAt"`
}

// Decision is what an approval created, so it can be undone.
type Decision struct {
	EvidenceID   string `json:"evidenceId,omitempty"`
	HypothesisID string `json:"hypothesisId,omitempty"` // a hypothesis created by this approval
}

// Candidate states.
const (
	CandidatePending   = "pending"
	CandidateApproved  = "approved"
	CandidateEdited    = "edited"
	CandidateDiscarded = "discarded"
)

// NewCandidate is a candidate to queue. State is pending, or discarded for
// sensitive content (O13 기본 버림 — decided_at stays empty: nobody decided).
type NewCandidate struct {
	Payload        []byte
	SensitiveFlags []string
	State          string
}

// ApproveInput turns a candidate into evidence. Evidence.Links and
// NewHypothesis follow AddEvidence's rules; ScenarioID links the prepared
// question it answered (D3).
type ApproveInput struct {
	Evidence NewEvidence
	// SourceKind is the evidence source (SourceMeeting when empty).
	SourceKind string
	SourceID   string
	ScenarioID *string
	Edited     bool
	// Auto: 자동 수집 후보를 승인 없이 근거로 넣는다(028 evidence.auto_at, 화면은 'AI 초안').
	Auto bool
}

const candidateColumns = `id, member_id, source_kind, source_id, payload, sensitive_flags, state, decided_at, decision, created_at`

func scanCandidate(row rowScanner, extra ...any) (Candidate, error) {
	var c Candidate
	var flags, decision sql.NullString
	var payload string
	dest := append([]any{&c.ID, &c.MemberID, &c.SourceKind, &c.SourceID, &payload, &flags, &c.State, &c.DecidedAt, &decision, &c.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return c, err
	}
	c.Payload = json.RawMessage(payload)
	c.SensitiveFlags = []string{}
	if flags.Valid && flags.String != "" {
		if err := json.Unmarshal([]byte(flags.String), &c.SensitiveFlags); err != nil {
			return c, fmt.Errorf("decode sensitive flags: %w", err)
		}
	}
	if decision.Valid && decision.String != "" {
		c.Decision = &Decision{}
		if err := json.Unmarshal([]byte(decision.String), c.Decision); err != nil {
			return c, fmt.Errorf("decode decision: %w", err)
		}
	}
	return c, nil
}

// ReplaceMeetingCandidates swaps the undecided candidates of a meeting for a
// new extraction ("후보 다시 뽑기"). Decided ones (approved, edited, discarded
// by the user) are kept.
func (s *SQLiteStore) ReplaceMeetingCandidates(ctx context.Context, memberID, meetingID string, cands []NewCandidate, states []NewStateCandidate) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.replaceCandidates(ctx, tx, memberID, SourceMeeting, meetingID, cands); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM state_candidates WHERE source_kind = 'meeting' AND source_id = ? AND state = 'pending'`, meetingID); err != nil {
			return fmt.Errorf("clear state candidates: %w", err)
		}
		for _, c := range states {
			if err := s.insertStateCandidate(ctx, tx, memberID, meetingID, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// Candidate sources (evidence.source_kind / evidence_candidates.source_kind).
const (
	SourceMeeting          = "meeting"
	SourceRehearsalOutcome = "rehearsal_outcome"
)

// ReplaceSourceCandidates is ReplaceMeetingCandidates for another source
// (a rehearsal's actual reaction, 보정 행동 1) — evidence candidates only.
func (s *SQLiteStore) ReplaceSourceCandidates(ctx context.Context, memberID, sourceKind, sourceID string, cands []NewCandidate) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		return s.replaceCandidates(ctx, tx, memberID, sourceKind, sourceID, cands)
	})
}

func (s *SQLiteStore) replaceCandidates(ctx context.Context, tx *sql.Tx, memberID, sourceKind, sourceID string, cands []NewCandidate) error {
	// 판단 점검에서 넣은 슬랙 후보(payload.fromCheck)는 사용자가 고른 것이라 '다시 뽑기'로 지우지 않는다.
	if _, err := tx.ExecContext(ctx, `DELETE FROM evidence_candidates WHERE source_kind = ? AND source_id = ? AND decided_at IS NULL
		AND json_extract(payload, '$.fromCheck') IS NULL`, sourceKind, sourceID); err != nil {
		return fmt.Errorf("clear candidates: %w", err)
	}
	for _, c := range cands {
		if err := s.insertCandidate(ctx, tx, memberID, sourceKind, sourceID, c); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) insertCandidate(ctx context.Context, tx *sql.Tx, memberID, sourceKind, sourceID string, c NewCandidate) error {
	flags, err := json.Marshal(nonNilStrings(c.SensitiveFlags))
	if err != nil {
		return fmt.Errorf("encode flags: %w", err)
	}
	state := c.State
	if state != CandidateDiscarded {
		state = CandidatePending
	}
	now := s.now()
	_, err = tx.ExecContext(ctx, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, sensitive_flags, state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, NewID(now), memberID, sourceKind, sourceID, string(c.Payload), string(flags), state, formatTime(now))
	if err != nil {
		return fmt.Errorf("insert candidate: %w", err)
	}
	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ListMeetingCandidates returns a meeting's candidates in extraction order.
func (s *SQLiteStore) ListMeetingCandidates(ctx context.Context, meetingID string) ([]Candidate, error) {
	return s.ListSourceCandidates(ctx, SourceMeeting, meetingID)
}

// ListSourceCandidates returns one source's candidates in extraction order.
func (s *SQLiteStore) ListSourceCandidates(ctx context.Context, sourceKind, sourceID string) ([]Candidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+candidateColumns+` FROM evidence_candidates
		WHERE source_kind = ? AND source_id = ? ORDER BY created_at, rowid`, sourceKind, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list candidates: %w", err)
	}
	defer rows.Close()
	out := []Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan candidate: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetCandidate(ctx context.Context, id string) (Candidate, error) {
	c, err := scanCandidate(s.db.QueryRowContext(ctx, `SELECT `+candidateColumns+` FROM evidence_candidates WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("get candidate: %w", err)
	}
	return c, nil
}

// ApproveCandidate stores the evidence, links it, refreshes the axis
// confidence cache and marks the candidate approved or edited — one
// transaction. Only undecided or discarded candidates can be approved.
func (s *SQLiteStore) ApproveCandidate(ctx context.Context, candidateID string, in ApproveInput) (Candidate, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		c, err := scanCandidate(tx.QueryRowContext(ctx, `SELECT `+candidateColumns+` FROM evidence_candidates WHERE id = ?`, candidateID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get candidate: %w", err)
		}
		if c.State == CandidateApproved || c.State == CandidateEdited {
			return invalid("candidate.already_approved")
		}
		in.Evidence.MemberID = c.MemberID
		d, err := s.insertCandidateEvidence(ctx, tx, candidateID, in)
		if err != nil {
			return err
		}
		return s.setCandidateState(ctx, tx, candidateID, stateFor(in.Edited), &d)
	})
	if err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(ctx, candidateID)
}

func stateFor(edited bool) string {
	if edited {
		return CandidateEdited
	}
	return CandidateApproved
}

func (s *SQLiteStore) insertCandidateEvidence(ctx context.Context, tx *sql.Tx, candidateID string, in ApproveInput) (Decision, error) {
	ev := in.Evidence
	if err := traitAxis(ctx, tx, ev.AxisKey); err != nil {
		return Decision{}, err
	}
	polarity, err := evidencePolarity(ev)
	if err != nil {
		return Decision{}, err
	}
	links, err := s.resolveLinks(ctx, tx, ev)
	if err != nil {
		return Decision{}, err
	}
	d := Decision{}
	if ev.NewHypothesis != nil {
		d.HypothesisID = links[len(links)-1].HypothesisID
	}
	now := s.now()
	d.EvidenceID = NewID(now)
	kind := in.SourceKind
	if kind == "" {
		kind = SourceMeeting
	}
	var autoAt any
	if in.Auto {
		autoAt = formatTime(now)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO evidence
		(id, member_id, axis_key, source_kind, source_id, observed_at, mode, grade, quote, situation, behavior, polarity, explanation_check, scenario_id, from_candidate_id, edited, auto_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.EvidenceID, ev.MemberID, ev.AxisKey, kind, in.SourceID, ev.ObservedAt, ev.Mode, ev.Grade, ev.Quote, ev.Situation, ev.Behavior, polarity,
		explanationCheck(ev, polarity), in.ScenarioID, candidateID, in.Edited, autoAt, formatTime(now)); err != nil {
		return Decision{}, fmt.Errorf("insert evidence: %w", err)
	}
	for _, l := range links {
		if _, err := tx.ExecContext(ctx, `INSERT INTO hypothesis_evidence (hypothesis_id, evidence_id, stance) VALUES (?, ?, ?)`,
			l.HypothesisID, d.EvidenceID, l.Stance); err != nil {
			return Decision{}, fmt.Errorf("link evidence: %w", err)
		}
	}
	return d, s.refreshAxisCache(ctx, tx, ev.MemberID, ev.AxisKey)
}

func (s *SQLiteStore) setCandidateState(ctx context.Context, tx *sql.Tx, id, state string, d *Decision) error {
	var decided, decision any
	if state != CandidatePending {
		decided = formatTime(s.now())
	}
	if d != nil {
		b, err := json.Marshal(d)
		if err != nil {
			return fmt.Errorf("encode decision: %w", err)
		}
		decision = string(b)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE evidence_candidates SET state = ?, decided_at = ?, decision = ? WHERE id = ?`,
		state, decided, decision, id); err != nil {
		return fmt.Errorf("update candidate: %w", err)
	}
	return nil
}

// DiscardCandidate marks a candidate discarded (버림). Approved ones are undone first.
func (s *SQLiteStore) DiscardCandidate(ctx context.Context, id string) (Candidate, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.undoCandidate(ctx, tx, id); err != nil {
			return err
		}
		return s.setCandidateState(ctx, tx, id, CandidateDiscarded, nil)
	})
	if err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(ctx, id)
}

// UndoCandidate puts a decided candidate back to pending (되돌리기): an
// approval's evidence is deleted, with the hypothesis it created when no
// other evidence uses it, and the axis cache is refreshed.
func (s *SQLiteStore) UndoCandidate(ctx context.Context, id string) (Candidate, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.undoCandidate(ctx, tx, id); err != nil {
			return err
		}
		return s.setCandidateState(ctx, tx, id, CandidatePending, nil)
	})
	if err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(ctx, id)
}

func (s *SQLiteStore) undoCandidate(ctx context.Context, tx *sql.Tx, id string) error {
	c, err := scanCandidate(tx.QueryRowContext(ctx, `SELECT `+candidateColumns+` FROM evidence_candidates WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("get candidate: %w", err)
	}
	if c.Decision == nil || c.Decision.EvidenceID == "" {
		return nil
	}
	var axisKey string
	err = tx.QueryRowContext(ctx, `SELECT axis_key FROM evidence WHERE id = ?`, c.Decision.EvidenceID).Scan(&axisKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the evidence was already removed (member data cleanup)
	}
	if err != nil {
		return fmt.Errorf("get evidence: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM evidence WHERE id = ?`, c.Decision.EvidenceID); err != nil {
		return fmt.Errorf("delete evidence: %w", err)
	}
	if h := c.Decision.HypothesisID; h != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM hypotheses WHERE id = ? AND NOT EXISTS
			(SELECT 1 FROM hypothesis_evidence WHERE hypothesis_id = ?)`, h, h); err != nil {
			return fmt.Errorf("delete hypothesis: %w", err)
		}
	}
	return s.refreshAxisCache(ctx, tx, c.MemberID, axisKey)
}
