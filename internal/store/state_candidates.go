package store

import (
	"context"
	"database/sql"
	"fmt"
)

// StateCandidate is one state_candidates row: axis and quote only — the level
// is the user's to choose (지시 8, 상태 자동 판정 금지).
type StateCandidate struct {
	ID          string  `json:"id"`
	MemberID    string  `json:"memberId"`
	AxisKey     string  `json:"axisKey"`
	SourceKind  string  `json:"sourceKind"`
	SourceID    string  `json:"sourceId"`
	Quote       string  `json:"quote"`
	QuoteKind   string  `json:"quoteKind"`
	StatedLevel *int    `json:"statedLevel"`
	State       string  `json:"state"`
	DecidedAt   *string `json:"decidedAt"`
	CreatedAt   string  `json:"createdAt"`
}

// NewStateCandidate is a validated, restored state candidate.
type NewStateCandidate struct {
	AxisKey     string
	Quote       string
	QuoteKind   string
	StatedLevel *int
}

func (s *SQLiteStore) insertStateCandidate(ctx context.Context, tx *sql.Tx, memberID, meetingID string, c NewStateCandidate) error {
	now := s.now()
	_, err := tx.ExecContext(ctx, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, created_at)
		VALUES (?, ?, ?, 'meeting', ?, ?, ?, ?, 'pending', ?)`, NewID(now), memberID, c.AxisKey, meetingID, c.Quote, c.QuoteKind, c.StatedLevel, formatTime(now))
	if err != nil {
		return fmt.Errorf("insert state candidate: %w", err)
	}
	return nil
}

// ListMeetingStateCandidates returns a meeting's state-check candidates.
func (s *SQLiteStore) ListMeetingStateCandidates(ctx context.Context, meetingID string) ([]StateCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, decided_at, created_at
		FROM state_candidates WHERE source_kind = 'meeting' AND source_id = ? ORDER BY created_at, rowid`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list state candidates: %w", err)
	}
	defer rows.Close()
	out := []StateCandidate{}
	for rows.Next() {
		var c StateCandidate
		if err := rows.Scan(&c.ID, &c.MemberID, &c.AxisKey, &c.SourceKind, &c.SourceID, &c.Quote, &c.QuoteKind, &c.StatedLevel,
			&c.State, &c.DecidedAt, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan state candidate: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
