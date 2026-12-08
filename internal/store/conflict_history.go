package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ConflictPeriod is one span of hypotheses.conflict_history (migration 006):
// the hypothesis was '충돌' from Since until Until (nil = still in conflict).
type ConflictPeriod struct {
	Since string  `json:"since"`
	Until *string `json:"until,omitempty"`
}

// syncConflictHistory records a change of a hypothesis' conflict state seen
// at now: entering conflict opens a period, leaving it closes the open one.
// Only observed changes are written (conflict_rise needs "언제
// 충돌이 됐나"; see the 006 header for why history is not reconstructed).
func syncConflictHistory(ctx context.Context, q queryer, hypothesisID string, conflict bool, now time.Time) error {
	var raw string
	if err := q.QueryRowContext(ctx, `SELECT conflict_history FROM hypotheses WHERE id = ?`, hypothesisID).Scan(&raw); err != nil {
		return fmt.Errorf("read conflict history: %w", err)
	}
	periods, err := parseConflictHistory(raw)
	if err != nil {
		return fmt.Errorf("hypothesis %s: %w", hypothesisID, err)
	}
	open := len(periods) > 0 && periods[len(periods)-1].Until == nil
	switch {
	case conflict && !open:
		periods = append(periods, ConflictPeriod{Since: formatTime(now)})
	case !conflict && open:
		periods[len(periods)-1].Until = ptr(formatTime(now))
	default:
		return nil
	}
	b, err := json.Marshal(periods)
	if err != nil {
		return fmt.Errorf("conflict history: %w", err)
	}
	if _, err := q.ExecContext(ctx, `UPDATE hypotheses SET conflict_history = ? WHERE id = ?`, string(b), hypothesisID); err != nil {
		return fmt.Errorf("write conflict history: %w", err)
	}
	return nil
}

func parseConflictHistory(raw string) ([]ConflictPeriod, error) {
	periods := []ConflictPeriod{}
	if raw == "" {
		return periods, nil
	}
	if err := json.Unmarshal([]byte(raw), &periods); err != nil {
		return nil, fmt.Errorf("conflict history %q: %w", raw, err)
	}
	return periods, nil
}

// closeRetiredConflicts ends the open period of retired hypotheses: a
// retired sentence is no longer an active conflict.
func closeRetiredConflicts(ctx context.Context, q queryer, memberID string, now time.Time) error {
	// syncConflictHistory is a no-op for a history whose last period is closed.
	rows, err := q.QueryContext(ctx, `SELECT id FROM hypotheses WHERE member_id = ? AND status != 'active'
		AND conflict_history != '[]'`, memberID)
	if err != nil {
		return fmt.Errorf("list retired conflicts: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan retired conflict: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("list retired conflicts: %w", err)
	}
	for _, id := range ids {
		if err := syncConflictHistory(ctx, q, id, false, now); err != nil {
			return err
		}
	}
	return nil
}
