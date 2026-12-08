package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Candidate decision states (state_candidates.state).
const (
	StateCandidatePending   = "pending"
	StateCandidateConfirmed = "confirmed"
	StateCandidateDiscarded = "discarded"
)

// StateCandidateConfirm is the user's decision on an AI state candidate: the
// level is always theirs (지시 8). Level nil = '모름' (state_checks
// stores NULL, same as a manual check). ObservedAt nil = the source
// meeting's day, or today.
type StateCandidateConfirm struct {
	Level      *int
	BasisNote  string
	BasisMode  string
	ObservedAt *string
}

const stateCandidateColumns = `id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, decided_at, created_at`

func scanStateCandidate(row rowScanner) (StateCandidate, error) {
	var c StateCandidate
	err := row.Scan(&c.ID, &c.MemberID, &c.AxisKey, &c.SourceKind, &c.SourceID, &c.Quote, &c.QuoteKind, &c.StatedLevel,
		&c.State, &c.DecidedAt, &c.CreatedAt)
	return c, err
}

func getStateCandidate(ctx context.Context, q queryer, id string) (StateCandidate, error) {
	c, err := scanStateCandidate(q.QueryRowContext(ctx, `SELECT `+stateCandidateColumns+` FROM state_candidates WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return StateCandidate{}, ErrNotFound
	}
	if err != nil {
		return StateCandidate{}, fmt.Errorf("get state candidate: %w", err)
	}
	return c, nil
}

// ListPendingStateCandidates returns a member's candidates still waiting
// for the user (any source), oldest first.
func (s *SQLiteStore) ListPendingStateCandidates(ctx context.Context, memberID string) ([]StateCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+stateCandidateColumns+` FROM state_candidates
		WHERE member_id = ? AND state = ? ORDER BY created_at, rowid`, memberID, StateCandidatePending)
	if err != nil {
		return nil, fmt.Errorf("list pending state candidates: %w", err)
	}
	defer rows.Close()
	out := []StateCandidate{}
	for rows.Next() {
		c, err := scanStateCandidate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan state candidate: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConfirmStateCandidate turns a pending candidate into a state_checks row
// with the level the user picked. Only from here can a candidate reach the
// graphs, signals or allocation.
func (s *SQLiteStore) ConfirmStateCandidate(ctx context.Context, id string, in StateCandidateConfirm) (StateCheck, error) {
	level := in.Level
	if err := validStateValue(level, in.BasisNote, in.BasisMode); err != nil {
		return StateCheck{}, err
	}
	var checkID string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		c, err := pendingCandidate(ctx, tx, id)
		if err != nil {
			return err
		}
		observed, err := candidateDay(ctx, tx, c, in.ObservedAt, formatTime(dayStart(s.now())))
		if err != nil {
			return err
		}
		checkID, err = s.insertStateRow(ctx, tx, stateRow{memberID: c.MemberID, axis: c.AxisKey, observedAt: observed, level: level,
			note: in.BasisNote, mode: in.BasisMode, sourceKind: "candidate", sourceID: &c.SourceID, candidateID: &c.ID})
		if err != nil {
			return err
		}
		return s.decideStateCandidate(ctx, tx, c.ID, StateCandidateConfirmed)
	})
	if err != nil {
		return StateCheck{}, err
	}
	return s.GetStateCheck(ctx, checkID)
}

// DiscardStateCandidate drops a pending candidate; nothing is written to state_checks.
func (s *SQLiteStore) DiscardStateCandidate(ctx context.Context, id string) (StateCandidate, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := pendingCandidate(ctx, tx, id); err != nil {
			return err
		}
		return s.decideStateCandidate(ctx, tx, id, StateCandidateDiscarded)
	})
	if err != nil {
		return StateCandidate{}, err
	}
	return getStateCandidate(ctx, s.db, id)
}

// UndoStateCandidate puts a decided candidate back to pending (되돌리기), the
// same meaning as UndoCandidate for evidence. A discard just returns to
// pending. A confirmation also deletes the check it made: the check was never
// fixed by the user, so no history is lost (design: fixed values stay as
// history — a check that was already fixed cannot be undone, exclude it
// instead). Undoing a pending candidate changes nothing.
func (s *SQLiteStore) UndoStateCandidate(ctx context.Context, id string) (StateCandidate, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		c, err := getStateCandidate(ctx, tx, id)
		if err != nil {
			return err
		}
		switch c.State {
		case StateCandidatePending:
			return nil
		case StateCandidateConfirmed:
			if err := deleteCandidateCheck(ctx, tx, id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE state_candidates SET state = ?, decided_at = NULL WHERE id = ?`, StateCandidatePending, id)
		return wrapErr("undo state candidate", err)
	})
	if err != nil {
		return StateCandidate{}, err
	}
	return getStateCandidate(ctx, s.db, id)
}

// deleteCandidateCheck removes the check made from a candidate unless it was
// fixed afterwards (a fix row carries the same candidate_id).
func deleteCandidateCheck(ctx context.Context, tx *sql.Tx, candidateID string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM state_checks WHERE candidate_id = ?`, candidateID).Scan(&n); err != nil {
		return fmt.Errorf("count candidate checks: %w", err)
	}
	if n > 1 {
		return invalid("state.candidate_edited")
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM state_checks WHERE candidate_id = ?`, candidateID)
	return wrapErr("delete candidate check", err)
}

func pendingCandidate(ctx context.Context, q queryer, id string) (StateCandidate, error) {
	c, err := getStateCandidate(ctx, q, id)
	if err != nil {
		return StateCandidate{}, err
	}
	if c.State != StateCandidatePending {
		return StateCandidate{}, invalid("state.candidate_decided")
	}
	return c, nil
}

func (s *SQLiteStore) decideStateCandidate(ctx context.Context, tx *sql.Tx, id, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE state_candidates SET state = ?, decided_at = ? WHERE id = ?`, state, formatTime(s.now()), id)
	return wrapErr("decide state candidate", err)
}

// candidateDay: the user's day, else the source meeting's held day, else today.
func candidateDay(ctx context.Context, q queryer, c StateCandidate, chosen *string, today string) (string, error) {
	if chosen != nil && strings.TrimSpace(*chosen) != "" {
		return *chosen, nil
	}
	if c.SourceKind != "meeting" {
		return today, nil
	}
	var held sql.NullString
	err := q.QueryRowContext(ctx, `SELECT held_at FROM meetings WHERE id = ?`, c.SourceID).Scan(&held)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("candidate meeting day: %w", err)
	}
	if held.Valid && held.String != "" {
		return held.String, nil
	}
	return today, nil
}
