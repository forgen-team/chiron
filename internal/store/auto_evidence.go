package store

import (
	"context"
	"fmt"
)

// PendingSourceCandidates lists the undecided candidates of one source kind
// (자동 반영: 슬랙), oldest first. memberID "" = every member.
func (s *SQLiteStore) PendingSourceCandidates(ctx context.Context, sourceKind, memberID string) ([]Candidate, error) {
	q := `SELECT ` + candidateColumns + ` FROM evidence_candidates WHERE source_kind = ? AND state = ?`
	args := []any{sourceKind, CandidatePending}
	if memberID != "" {
		q += ` AND member_id = ?`
		args = append(args, memberID)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("pending candidates: %w", err)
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

// StalePortraitMembers lists active members whose evidence changed after the
// last portrait draft (근거가 새로 들어왔거나 빠졌는데 초안이 그 전 것) — or who
// have evidence and no draft at all. Names order.
func (s *SQLiteStore) StalePortraitMembers(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id FROM members m
		LEFT JOIN member_portraits p ON p.member_id = m.id
		WHERE m.archived_at IS NULL AND (EXISTS (
			SELECT 1 FROM evidence e WHERE e.member_id = m.id
			AND (e.created_at > COALESCE(p.drafted_at, '') OR COALESCE(e.excluded_at, '') > COALESCE(p.drafted_at, '')))
			-- 옛 계약(왜·6축 요약 없음)으로 만든 AI 초안은 한 번 다시 만든다(032).
			OR (p.draft_source = 'ai' AND COALESCE(p.contract, '') <> ?))
		ORDER BY m.display_name, m.id`, PortraitContract)
	if err != nil {
		return nil, fmt.Errorf("stale portraits: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
