package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Rehearsal is one rehearsals row. MyPredictionAt is
// nil until the owner locks a prediction: branches are never generated
// before that (앵커링 방지, the server answers 409).
type Rehearsal struct {
	ID              string          `json:"id"`
	MemberID        string          `json:"memberId"`
	Situation       string          `json:"situation"`
	MyPrediction    string          `json:"myPrediction"`
	MyPredictionAt  *string         `json:"myPredictionAt"`
	PersonaSnapshot json.RawMessage `json:"-"`
	ActualReaction  *string         `json:"actualReaction"`
	ActualBranchID  *string         `json:"actualBranchId"`
	MyPredictionHit *float64        `json:"myPredictionHit"`
	OutcomeAt       *string         `json:"outcomeAt"`
	ExtractionState *string         `json:"extractionState"`
	ExtractionNotes json.RawMessage `json:"-"`
	CreatedAt       string          `json:"createdAt"`
}

// RehearsalSummary is a row of the practice list.
type RehearsalSummary struct {
	Rehearsal
	MemberName  string `json:"memberName"`
	BranchCount int    `json:"branchCount"`
}

// RehearsalBranch is one possible reaction (rank 1 = the agent's most likely).
type RehearsalBranch struct {
	ID          string          `json:"id"`
	RehearsalID string          `json:"rehearsalId"`
	Rank        int             `json:"rank"`
	Summary     string          `json:"summary"`
	SampleReply string          `json:"sampleReply"`
	Basis       json.RawMessage `json:"basis"`
	FromUnknown bool            `json:"fromUnknown"`
	// GaveReasonFirst is the owner's own feedback check "첫마디에 이유·맥락을
	// 말했나" (규칙, R3): nil = not checked yet. Not part of D1.
	GaveReasonFirst *bool `json:"gaveReasonFirst"`
}

// NewBranch is a validated, restored branch to store.
type NewBranch struct {
	Rank        int
	Summary     string
	SampleReply string
	Basis       []byte
	FromUnknown bool
}

// RehearsalTurn is one line of the speaking practice or the coach feedback.
type RehearsalTurn struct {
	ID          string  `json:"id"`
	RehearsalID string  `json:"rehearsalId"`
	BranchID    *string `json:"branchId"`
	Speaker     string  `json:"speaker"`
	Text        string  `json:"text"`
	CreatedAt   string  `json:"createdAt"`
}

// Turn speakers (rehearsal_turns.speaker).
const (
	SpeakerMe    = "me"
	SpeakerAgent = "agent"
	SpeakerCoach = "coach"
)

// RehearsalOutcome is one recorded result for the D1 numbers.
type RehearsalOutcome struct {
	RehearsalID string
	MemberID    string
	OutcomeAt   string
	BranchCount int
	ActualRank  *int // nil = 없음(no branch matched)
	Hit         float64
}

// ConflictError: the request does not fit the rehearsal's current step (409).
type ConflictError struct{ Msg i18n.Msg }

func (e *ConflictError) Error() string { return e.Msg.Text() }

func conflict(key string) error { return &ConflictError{Msg: i18n.M(key)} }

const rehearsalColumns = `r.id, r.member_id, r.situation, r.my_prediction, r.my_prediction_at, r.persona_snapshot,
	r.actual_reaction, r.actual_branch_id, r.my_prediction_hit, r.outcome_at, r.extraction_state, r.extraction_notes, r.created_at`

func scanRehearsal(row rowScanner, extra ...any) (Rehearsal, error) {
	var r Rehearsal
	var at, snapshot, notes sql.NullString
	dest := append([]any{&r.ID, &r.MemberID, &r.Situation, &r.MyPrediction, &at, &snapshot, &r.ActualReaction, &r.ActualBranchID,
		&r.MyPredictionHit, &r.OutcomeAt, &r.ExtractionState, &notes, &r.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return r, err
	}
	if at.Valid && at.String != "" {
		r.MyPredictionAt = &at.String
	}
	if snapshot.Valid && snapshot.String != "" {
		r.PersonaSnapshot = json.RawMessage(snapshot.String)
	}
	if notes.Valid && notes.String != "" {
		r.ExtractionNotes = json.RawMessage(notes.String)
	}
	return r, nil
}

// CreateRehearsal starts a rehearsal with its situation (① 상황). The
// prediction, persona snapshot and outcome are empty until their steps.
func (s *SQLiteStore) CreateRehearsal(ctx context.Context, memberID, situation string) (Rehearsal, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return Rehearsal{}, err
	}
	now := s.now()
	id := NewID(now)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, extraction_state, created_at)
		VALUES (?, ?, ?, '', '', '', ?, ?)`, id, memberID, situation, ExtractionNone, formatTime(now)); err != nil {
		return Rehearsal{}, fmt.Errorf("insert rehearsal: %w", err)
	}
	return s.GetRehearsal(ctx, id)
}

func (s *SQLiteStore) GetRehearsal(ctx context.Context, id string) (Rehearsal, error) {
	return getRehearsal(ctx, s.db, id)
}

func getRehearsal(ctx context.Context, q queryer, id string) (Rehearsal, error) {
	r, err := scanRehearsal(q.QueryRowContext(ctx, `SELECT `+rehearsalColumns+` FROM rehearsals r WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("get rehearsal: %w", err)
	}
	return r, nil
}

// ListRehearsals lists rehearsals ("" = every member): those waiting for a
// result first (branches made, no outcome), then newest first (연습 목록).
func (s *SQLiteStore) ListRehearsals(ctx context.Context, memberID string) ([]RehearsalSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+rehearsalColumns+`, m.display_name,
		(SELECT COUNT(*) FROM rehearsal_branches b WHERE b.rehearsal_id = r.id) AS n
		FROM rehearsals r JOIN members m ON m.id = r.member_id
		WHERE (? = '' OR r.member_id = ?)
		ORDER BY (n > 0 AND r.outcome_at IS NULL) DESC, r.created_at DESC, r.id DESC`, memberID, memberID)
	if err != nil {
		return nil, fmt.Errorf("list rehearsals: %w", err)
	}
	defer rows.Close()
	out := []RehearsalSummary{}
	for rows.Next() {
		var sum RehearsalSummary
		r, err := scanRehearsal(rows, &sum.MemberName, &sum.BranchCount)
		if err != nil {
			return nil, fmt.Errorf("scan rehearsal: %w", err)
		}
		sum.Rehearsal = r
		out = append(out, sum)
	}
	return out, rows.Err()
}

// LockPrediction stores the owner's prediction (② 내 예측). It can be written
// only once: after that it is locked, so it cannot be bent toward the branches.
func (s *SQLiteStore) LockPrediction(ctx context.Context, id, prediction string) (Rehearsal, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE rehearsals SET my_prediction = ?, my_prediction_at = ? WHERE id = ? AND my_prediction_at = ''`,
		prediction, formatTime(s.now()), id)
	if err != nil {
		return Rehearsal{}, fmt.Errorf("lock prediction: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if _, gerr := s.GetRehearsal(ctx, id); gerr != nil {
			return Rehearsal{}, gerr
		}
		return Rehearsal{}, conflict("rehearsal.prediction_locked")
	}
	return s.GetRehearsal(ctx, id)
}

// SaveBranches stores the generated branches with the persona snapshot (③).
// The prediction must be locked and no branches may exist yet (one transaction,
// so two clicks cannot both store branches).
func (s *SQLiteStore) SaveBranches(ctx context.Context, id string, snapshot []byte, branches []NewBranch) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		r, err := getRehearsal(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := branchesAllowed(ctx, tx, r); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE rehearsals SET persona_snapshot = ? WHERE id = ?`, string(snapshot), id); err != nil {
			return fmt.Errorf("save snapshot: %w", err)
		}
		for _, b := range branches {
			if _, err := tx.ExecContext(ctx, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis, from_unknown)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, NewID(s.now()), id, b.Rank, b.Summary, b.SampleReply, string(b.Basis), b.FromUnknown); err != nil {
				return fmt.Errorf("insert branch: %w", err)
			}
		}
		return nil
	})
}

// BranchesAllowed reports why branches cannot be generated now (nil = allowed).
func (s *SQLiteStore) BranchesAllowed(ctx context.Context, id string) error {
	r, err := s.GetRehearsal(ctx, id)
	if err != nil {
		return err
	}
	return branchesAllowed(ctx, s.db, r)
}

func branchesAllowed(ctx context.Context, q queryer, r Rehearsal) error {
	if r.MyPredictionAt == nil {
		return conflict("rehearsal.prediction_first")
	}
	n, err := countBranches(ctx, q, r.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return conflict("rehearsal.branches_exist")
	}
	return nil
}

func countBranches(ctx context.Context, q queryer, id string) (int, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM rehearsal_branches WHERE rehearsal_id = ?`, id).Scan(&n); err != nil {
		return 0, fmt.Errorf("count branches: %w", err)
	}
	return n, nil
}

func (s *SQLiteStore) ListBranches(ctx context.Context, id string) ([]RehearsalBranch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, rehearsal_id, rank, summary, sample_reply, basis, from_unknown, gave_reason_first
		FROM rehearsal_branches WHERE rehearsal_id = ? ORDER BY rank, id`, id)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	defer rows.Close()
	out := []RehearsalBranch{}
	for rows.Next() {
		var b RehearsalBranch
		var basis string
		if err := rows.Scan(&b.ID, &b.RehearsalID, &b.Rank, &b.Summary, &b.SampleReply, &basis, &b.FromUnknown, &b.GaveReasonFirst); err != nil {
			return nil, fmt.Errorf("scan branch: %w", err)
		}
		b.Basis = json.RawMessage(basis)
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddTurn appends a practice line (me / agent) or a coach feedback line.
func (s *SQLiteStore) AddTurn(ctx context.Context, id string, branchID *string, speaker, text string) (RehearsalTurn, error) {
	now := s.now()
	t := RehearsalTurn{ID: NewID(now), RehearsalID: id, BranchID: branchID, Speaker: speaker, Text: text, CreatedAt: formatTime(now)}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO rehearsal_turns (id, rehearsal_id, branch_id, speaker, text, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		t.ID, id, branchID, speaker, text, t.CreatedAt); err != nil {
		return t, fmt.Errorf("insert turn: %w", err)
	}
	return t, nil
}

func (s *SQLiteStore) ListTurns(ctx context.Context, id string) ([]RehearsalTurn, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, rehearsal_id, branch_id, speaker, text, created_at
		FROM rehearsal_turns WHERE rehearsal_id = ? ORDER BY created_at, rowid`, id)
	if err != nil {
		return nil, fmt.Errorf("list turns: %w", err)
	}
	defer rows.Close()
	out := []RehearsalTurn{}
	for rows.Next() {
		var t RehearsalTurn
		if err := rows.Scan(&t.ID, &t.RehearsalID, &t.BranchID, &t.Speaker, &t.Text, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan turn: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveOutcome records ⑤ 실제 결과. branchID nil = 맞은 갈래 없음; it must be
// one of this rehearsal's branches, and branches must exist (D1 needs them).
// Saving again replaces the result (고치기).
func (s *SQLiteStore) SaveOutcome(ctx context.Context, id, actual string, branchID *string, hit float64) (Rehearsal, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := getRehearsal(ctx, tx, id); err != nil {
			return err
		}
		n, err := countBranches(ctx, tx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return conflict("rehearsal.branches_first")
		}
		if branchID != nil {
			var one int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM rehearsal_branches WHERE id = ? AND rehearsal_id = ?`, *branchID, id).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("rehearsal.not_its_branch")
			}
			if err != nil {
				return fmt.Errorf("check branch: %w", err)
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE rehearsals SET actual_reaction = ?, actual_branch_id = ?, my_prediction_hit = ?, outcome_at = ? WHERE id = ?`,
			actual, branchID, hit, formatTime(s.now()), id)
		return err
	})
	if err != nil {
		return Rehearsal{}, err
	}
	return s.GetRehearsal(ctx, id)
}

// SetRehearsalExtraction stores the outcome extraction state and notes.
func (s *SQLiteStore) SetRehearsalExtraction(ctx context.Context, id, state string, notes []byte) error {
	var n any
	if notes != nil {
		n = string(notes)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE rehearsals SET extraction_state = ?, extraction_notes = ? WHERE id = ?`, state, n, id)
	if err != nil {
		return fmt.Errorf("set extraction: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteRehearsal removes the rehearsal with its branches, turns and
// undecided outcome candidates (approved evidence stays with the member).
func (s *SQLiteStore) DeleteRehearsal(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM rehearsals WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("delete rehearsal: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM evidence_candidates WHERE source_kind = ? AND source_id = ? AND state IN ('pending', 'discarded')`,
			SourceRehearsalOutcome, id)
		return err
	})
}

// ListOutcomes returns recorded results ("" = every member) oldest first, for D1.
func (s *SQLiteStore) ListOutcomes(ctx context.Context, memberID string) ([]RehearsalOutcome, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.member_id, r.outcome_at, r.my_prediction_hit,
		(SELECT COUNT(*) FROM rehearsal_branches b WHERE b.rehearsal_id = r.id),
		(SELECT b.rank FROM rehearsal_branches b WHERE b.id = r.actual_branch_id)
		FROM rehearsals r WHERE r.outcome_at IS NOT NULL AND (? = '' OR r.member_id = ?)
		ORDER BY r.outcome_at, r.id`, memberID, memberID)
	if err != nil {
		return nil, fmt.Errorf("list outcomes: %w", err)
	}
	defer rows.Close()
	out := []RehearsalOutcome{}
	for rows.Next() {
		var o RehearsalOutcome
		var hit sql.NullFloat64
		if err := rows.Scan(&o.RehearsalID, &o.MemberID, &o.OutcomeAt, &hit, &o.BranchCount, &o.ActualRank); err != nil {
			return nil, fmt.Errorf("scan outcome: %w", err)
		}
		o.Hit = hit.Float64
		out = append(out, o)
	}
	return out, rows.Err()
}

// SensitiveEvidenceIDs lists the member's evidence approved from a candidate
// flagged as sensitive (health, family …, O13). They count for confidence
// like any approved evidence but are never put into the persona prompt.
func (s *SQLiteStore) SensitiveEvidenceIDs(ctx context.Context, memberID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id FROM evidence e JOIN evidence_candidates c ON c.id = e.from_candidate_id
		WHERE e.member_id = ? AND c.sensitive_flags IS NOT NULL AND c.sensitive_flags NOT IN ('', '[]')`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list sensitive evidence: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan sensitive evidence: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SetReasonCheck stores the owner's "첫마디에 이유·맥락을 말했나" check on one
// practiced branch (R3). It is kept apart from the D1 hit rates.
func (s *SQLiteStore) SetReasonCheck(ctx context.Context, id, branchID string, gave bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE rehearsal_branches SET gave_reason_first = ?, gave_reason_checked_at = ?
		WHERE id = ? AND rehearsal_id = ?`, gave, formatTime(s.now()), branchID, id)
	if err != nil {
		return fmt.Errorf("set reason check: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("set reason check: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
