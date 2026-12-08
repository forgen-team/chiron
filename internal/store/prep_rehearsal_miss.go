package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/forgen-team/chiron/internal/persona"
)

// rehearsalMisses reads the member's last persona.MissStreak recorded
// rehearsal results (oldest first, the D1 order of ListOutcomes): whether the
// actual reaction was the rank-1 branch, and the axes of the rank-1 basis.
func rehearsalMisses(ctx context.Context, q queryer, memberID string) ([]persona.RehearsalResult, error) {
	rows, err := q.QueryContext(ctx, `SELECT COALESCE((SELECT b.rank FROM rehearsal_branches b WHERE b.id = r.actual_branch_id), 0),
		COALESCE((SELECT b.basis FROM rehearsal_branches b WHERE b.rehearsal_id = r.id AND b.rank = 1), '[]')
		FROM rehearsals r WHERE r.member_id = ? AND r.outcome_at IS NOT NULL
		ORDER BY r.outcome_at DESC, r.id DESC LIMIT ?`, memberID, persona.MissStreak)
	if err != nil {
		return nil, fmt.Errorf("rehearsal misses: %w", err)
	}
	defer rows.Close()
	var out []persona.RehearsalResult
	for rows.Next() {
		var rank int
		var basis string
		if err := rows.Scan(&rank, &basis); err != nil {
			return nil, fmt.Errorf("scan rehearsal miss: %w", err)
		}
		axes, err := basisAxes(basis)
		if err != nil {
			return nil, err
		}
		out = append(out, persona.RehearsalResult{TopHit: rank == 1, Axes: axes})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(out)
	return out, nil
}

// basisAxes reads the axis keys of a rehearsal_branches.basis JSON. The
// stored form is rehearse.Basis ("axisKey"); "axis_key" (the comment and
// the model's wire form) is read too.
func basisAxes(basis string) ([]string, error) {
	var entries []struct {
		AxisKey  string `json:"axisKey"`
		AxisKey2 string `json:"axis_key"`
	}
	if err := json.Unmarshal([]byte(basis), &entries); err != nil {
		return nil, fmt.Errorf("rehearsal branch basis: %w", err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.AxisKey == "" {
			e.AxisKey = e.AxisKey2
		}
		out = append(out, e.AxisKey)
	}
	return out, nil
}

// missedAxes is 보정 행동 (2) for the prep: the rank-1 axes of a miss streak.
func missedAxes(ctx context.Context, q queryer, memberID string) ([]string, error) {
	results, err := rehearsalMisses(ctx, q, memberID)
	if err != nil {
		return nil, err
	}
	return persona.MissedAxes(results), nil
}
