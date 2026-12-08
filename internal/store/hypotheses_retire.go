package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// RetiredHypothesis is a hypothesis the user retired (R4, status = retired)
// with why. It is shown folded under the axis and can be revived; it never
// counts toward confidence, scenarios or the persona (listHypotheses reads
// active rows only).
type RetiredHypothesis struct {
	ID           string  `json:"id"`
	AxisKey      string  `json:"axisKey"`
	Statement    string  `json:"statement"`
	Situation    *string `json:"situation"`
	RetiredAt    string  `json:"retiredAt"`
	RetireReason string  `json:"retireReason"`
}

// SetHypothesisRetired retires (reason required) or revives a hypothesis of
// the member and recomputes the axis cache in the same transaction. Retiring
// closes an open conflict period; reviving reopens it if it is still one.
func (s *SQLiteStore) SetHypothesisRetired(ctx context.Context, memberID, hypothesisID string, retired bool, reason *string) (Hypothesis, error) {
	if retired && (reason == nil || *reason == "") {
		return Hypothesis{}, invalid("hypothesis.retire_reason_required")
	}
	var axisKey string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT axis_key FROM hypotheses WHERE id = ? AND member_id = ?`, hypothesisID, memberID).Scan(&axisKey)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get hypothesis: %w", err)
		}
		now := s.now()
		if retired {
			_, err = tx.ExecContext(ctx, `UPDATE hypotheses SET status = 'retired', retired_at = COALESCE(retired_at, ?), retire_reason = ?, updated_at = ?
				WHERE id = ?`, formatTime(now), *reason, formatTime(now), hypothesisID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE hypotheses SET status = 'active', retired_at = NULL, retire_reason = NULL, updated_at = ?
				WHERE id = ?`, formatTime(now), hypothesisID)
		}
		if err != nil {
			return fmt.Errorf("retire hypothesis: %w", err)
		}
		if err := closeRetiredConflicts(ctx, tx, memberID, now); err != nil {
			return err
		}
		return s.refreshAxisCache(ctx, tx, memberID, axisKey)
	})
	if err != nil {
		return Hypothesis{}, err
	}
	return getHypothesis(ctx, s.db, hypothesisID)
}

func getHypothesis(ctx context.Context, q queryer, id string) (Hypothesis, error) {
	h, err := scanHypothesis(q.QueryRowContext(ctx, `SELECT `+hypothesisColumns+` FROM hypotheses WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Hypothesis{}, ErrNotFound
	}
	if err != nil {
		return Hypothesis{}, fmt.Errorf("get hypothesis: %w", err)
	}
	return h, nil
}

// listRetiredHypotheses returns the member's retired hypotheses, newest first.
func listRetiredHypotheses(ctx context.Context, q queryer, memberID string) ([]RetiredHypothesis, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, axis_key, statement, situation, COALESCE(retired_at, updated_at), COALESCE(retire_reason, '')
		FROM hypotheses WHERE member_id = ? AND status = 'retired' ORDER BY COALESCE(retired_at, updated_at) DESC, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list retired hypotheses: %w", err)
	}
	defer rows.Close()
	out := []RetiredHypothesis{}
	for rows.Next() {
		var h RetiredHypothesis
		if err := rows.Scan(&h.ID, &h.AxisKey, &h.Statement, &h.Situation, &h.RetiredAt, &h.RetireReason); err != nil {
			return nil, fmt.Errorf("scan retired hypothesis: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// attachRetired puts each retired hypothesis under its axis card.
func attachRetired(views []AxisView, retired []RetiredHypothesis) {
	for i := range views {
		for _, h := range retired {
			if h.AxisKey == views[i].Key {
				views[i].Retired = append(views[i].Retired, h)
			}
		}
	}
}
