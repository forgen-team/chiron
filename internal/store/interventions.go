package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Intervention is one interventions row: something the user did.
type Intervention struct {
	ID                string  `json:"id"`
	MemberID          string  `json:"memberId"`
	Kind              string  `json:"kind"`
	Summary           string  `json:"summary"`
	Reason            *string `json:"reason"`
	StartedOn         string  `json:"startedOn"`
	EndedOn           *string `json:"endedOn"`
	RelatedSignalID   *string `json:"relatedSignalId"`
	RelatedWorkItemID *string `json:"relatedWorkItemId"`
	Reflection        *string `json:"reflection"`
	CreatedAt         string  `json:"createdAt"`
	UpdatedAt         string  `json:"updatedAt"`
}

// InterventionKinds are the / kinds.
var InterventionKinds = map[string]bool{
	"reduce_load": true, "role_change": true, "praise_public": true, "praise_private": true,
	"meeting": true, "rest": true, "support": true, "other": true,
}

// NewIntervention is a validated create request.
type NewIntervention struct {
	MemberID          string
	Kind              string
	Summary           string
	Reason            *string
	StartedOn         string
	EndedOn           *string
	RelatedWorkItemID *string
}

// InterventionPatch changes only the non-nil fields; an empty EndedOn,
// Reason or Reflection clears it.
type InterventionPatch struct {
	Kind       *string
	Summary    *string
	Reason     *string
	StartedOn  *string
	EndedOn    *string
	Reflection *string
}

const interventionColumns = `id, member_id, kind, summary, reason, started_on, ended_on, related_signal_id, related_work_item_id,
	reflection, created_at, updated_at`

func scanIntervention(row rowScanner) (Intervention, error) {
	var iv Intervention
	err := row.Scan(&iv.ID, &iv.MemberID, &iv.Kind, &iv.Summary, &iv.Reason, &iv.StartedOn, &iv.EndedOn, &iv.RelatedSignalID,
		&iv.RelatedWorkItemID, &iv.Reflection, &iv.CreatedAt, &iv.UpdatedAt)
	return iv, err
}

// CreateIntervention records an intervention.
func (s *SQLiteStore) CreateIntervention(ctx context.Context, in NewIntervention) (Intervention, error) {
	if !InterventionKinds[in.Kind] {
		return Intervention{}, invalid("intervention.kind_required")
	}
	if in.EndedOn != nil && *in.EndedOn < in.StartedOn {
		return Intervention{}, invalid("intervention.end_before_start")
	}
	if err := memberExists(ctx, s.db, in.MemberID); err != nil {
		return Intervention{}, err
	}
	if in.RelatedWorkItemID != nil {
		if err := workItemOfMember(ctx, s.db, *in.RelatedWorkItemID, in.MemberID); err != nil {
			return Intervention{}, err
		}
	}
	now := s.now()
	id, ts := NewID(now), formatTime(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO interventions (`+interventionColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, NULL, ?, ?)`,
		id, in.MemberID, in.Kind, in.Summary, in.Reason, in.StartedOn, in.EndedOn, in.RelatedWorkItemID, ts, ts)
	if err != nil {
		return Intervention{}, fmt.Errorf("insert intervention: %w", err)
	}
	return s.GetIntervention(ctx, id)
}

func workItemOfMember(ctx context.Context, q queryer, itemID, memberID string) error {
	var owner string
	err := q.QueryRowContext(ctx, `SELECT member_id FROM work_items WHERE id = ?`, itemID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != memberID) {
		return invalid("member.not_their_item")
	}
	if err != nil {
		return fmt.Errorf("check work item: %w", err)
	}
	return nil
}

// GetIntervention returns one row.
func (s *SQLiteStore) GetIntervention(ctx context.Context, id string) (Intervention, error) {
	iv, err := scanIntervention(s.db.QueryRowContext(ctx, `SELECT `+interventionColumns+` FROM interventions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Intervention{}, ErrNotFound
	}
	if err != nil {
		return Intervention{}, fmt.Errorf("get intervention: %w", err)
	}
	return iv, nil
}

// ListInterventions returns a member's interventions, newest start first
// (per member only — no team-wide view).
func (s *SQLiteStore) ListInterventions(ctx context.Context, memberID string) ([]Intervention, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+interventionColumns+` FROM interventions WHERE member_id = ?
		ORDER BY started_on DESC, created_at DESC`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list interventions: %w", err)
	}
	defer rows.Close()
	out := []Intervention{}
	for rows.Next() {
		iv, err := scanIntervention(rows)
		if err != nil {
			return nil, fmt.Errorf("scan intervention: %w", err)
		}
		out = append(out, iv)
	}
	return out, rows.Err()
}

// UpdateIntervention applies the patch ("끝남 표시", 회고 메모, 고치기).
func (s *SQLiteStore) UpdateIntervention(ctx context.Context, id string, p InterventionPatch) (Intervention, error) {
	cur, err := s.GetIntervention(ctx, id)
	if err != nil {
		return Intervention{}, err
	}
	if p.Kind != nil && !InterventionKinds[*p.Kind] {
		return Intervention{}, invalid("intervention.kind_required")
	}
	start, end := cur.StartedOn, deref(cur.EndedOn)
	if p.StartedOn != nil {
		start = *p.StartedOn
	}
	if p.EndedOn != nil {
		end = *p.EndedOn
	}
	if end != "" && end < start {
		return Intervention{}, invalid("intervention.end_before_start")
	}
	sets, args := interventionSets(p)
	if len(sets) == 0 {
		return cur, nil
	}
	sets, args = append(sets, "updated_at = ?"), append(args, formatTime(s.now()), id)
	if _, err := s.db.ExecContext(ctx, `UPDATE interventions SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return Intervention{}, fmt.Errorf("update intervention: %w", err)
	}
	return s.GetIntervention(ctx, id)
}

func interventionSets(p InterventionPatch) ([]string, []any) {
	sets, args := []string{}, []any{}
	add := func(col string, v any) { sets, args = append(sets, col+" = ?"), append(args, v) }
	if p.Kind != nil {
		add("kind", *p.Kind)
	}
	if p.Summary != nil {
		add("summary", *p.Summary)
	}
	if p.StartedOn != nil {
		add("started_on", *p.StartedOn)
	}
	if p.Reason != nil {
		add("reason", nullIfEmpty(*p.Reason))
	}
	if p.EndedOn != nil {
		add("ended_on", nullIfEmpty(*p.EndedOn))
	}
	if p.Reflection != nil {
		add("reflection", nullIfEmpty(*p.Reflection))
	}
	return sets, args
}

// DeleteIntervention removes one intervention.
func (s *SQLiteStore) DeleteIntervention(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM interventions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete intervention: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}
