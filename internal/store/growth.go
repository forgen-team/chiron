package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
)

// 성장 기록(v5 ⑦, 마이그레이션 027): 이번 분기 목표(밀어줄 방향)와 근거를 종류별 칸으로.
// 칸: 받은 감사(thx) · 해낸 것(did) · 어려웠던 것(hard).
const (
	GrowthThanks = "thx"
	GrowthDid    = "did"
	GrowthHard   = "hard"
)

// Where a growth item comes from: a note the lead wrote, or approved evidence.
const (
	GrowthFromNote     = "note"
	GrowthFromEvidence = "evidence"
)

// Growth is the 성장 기록 tab of one member for this quarter.
type Growth struct {
	Quarter string `json:"quarter"` // 2026-Q4
	From    string `json:"from"`    // 분기 첫날 YYYY-MM-DD
	To      string `json:"to"`      // 분기 마지막 날
	// Goal is this quarter's goal (nil = 아직 정하지 않음).
	Goal *GrowthGoal `json:"goal"`
	// Push is 밀어줄 방향 from the portrait (022) — the screen shows it while Goal is nil.
	Push  *GrowthText  `json:"push"`
	Items []GrowthItem `json:"items"`
}

// GrowthGoal is one quarter's goal.
type GrowthGoal struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	UpdatedAt string `json:"updatedAt"`
}

// GrowthText is a title and a line under it.
type GrowthText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// GrowthItem is one line of a column.
type GrowthItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // thx | did | hard
	Text string `json:"text"`
	On   string `json:"on"` // YYYY-MM-DD
	// Source is the 출처 점: s = 슬랙 근거, m = 1:1·직접 적은 것.
	Source  string  `json:"source"`
	Origin  string  `json:"origin"` // note | evidence
	AxisKey *string `json:"axisKey"`
}

// NewGrowthNote is POST /v1/members/{id}/growth/notes. 있었던 날은 오늘.
type NewGrowthNote struct {
	Kind string
	Text string
}

// ValidGrowthKind reports a known column.
func ValidGrowthKind(k string) bool { return k == GrowthThanks || k == GrowthDid || k == GrowthHard }

// quarterOf is the quarter key and its first and last day.
func quarterOf(t time.Time) (key, from, to string) {
	q := (int(t.Month()) - 1) / 3
	start := time.Date(t.Year(), time.Month(q*3+1), 1, 0, 0, 0, 0, t.Location())
	end := start.AddDate(0, 3, -1)
	return fmt.Sprintf("%d-Q%d", t.Year(), q+1), start.Format(time.DateOnly), end.Format(time.DateOnly)
}

// GetGrowth reads this quarter's goal, the portrait push and the items:
// the lead's notes plus approved evidence observed this quarter — 주의할 점
// (해명 확인 대기 제외) → 어려웠던 것, 강점 중 행동(did) → 해낸 것. 말로 한
// 강점(선호·과거 사례)은 성장 기록에 넣지 않는다. Newest first.
func (s *SQLiteStore) GetGrowth(ctx context.Context, memberID string) (Growth, error) {
	portrait, err := s.GetPortrait(ctx, memberID) // ErrNotFound for an unknown member
	if err != nil {
		return Growth{}, err
	}
	key, from, to := quarterOf(s.now())
	g := Growth{Quarter: key, From: from, To: to, Items: []GrowthItem{}}
	if portrait.Push.Title != "" {
		g.Push = &GrowthText{Title: portrait.Push.Title, Body: portrait.Push.Body}
	}
	var goal GrowthGoal
	err = s.db.QueryRowContext(ctx, `SELECT title, body, updated_at FROM growth_goals WHERE member_id = ? AND quarter = ?`, memberID, key).
		Scan(&goal.Title, &goal.Body, &goal.UpdatedAt)
	switch {
	case err == nil:
		g.Goal = &goal
	case !errors.Is(err, sql.ErrNoRows):
		return Growth{}, fmt.Errorf("growth goal: %w", err)
	}
	notes, err := s.growthNotes(ctx, memberID, from, to)
	if err != nil {
		return Growth{}, err
	}
	g.Items = append(g.Items, notes...)
	// to 는 마지막 날 — 그날 시각이 붙은 observed_at 도 들도록 날짜 부분으로 견준다.
	evidence, err := listEvidence(ctx, s.db, `WHERE e.member_id = ? AND e.excluded_at IS NULL AND e.observed_at >= ? AND substr(e.observed_at, 1, 10) <= ?`, memberID, from, to)
	if err != nil {
		return Growth{}, err
	}
	for _, e := range evidence {
		kind := ""
		switch {
		case e.CountsAsCaution():
			kind = GrowthHard
		case polarityOr(e.Polarity) == PolarityStrength && e.Mode == "did":
			kind = GrowthDid
		default:
			continue
		}
		axis := e.AxisKey
		src := "m"
		if e.SourceKind == "slack" {
			src = "s"
		}
		g.Items = append(g.Items, GrowthItem{ID: e.ID, Kind: kind, Text: e.Quote, On: dayOf(e.ObservedAt), Source: src, Origin: GrowthFromEvidence, AxisKey: &axis})
	}
	sort.SliceStable(g.Items, func(i, j int) bool { return g.Items[i].On > g.Items[j].On })
	return g, nil
}

func (s *SQLiteStore) growthNotes(ctx context.Context, memberID, from, to string) ([]GrowthItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, text, happened_on FROM growth_notes
		WHERE member_id = ? AND happened_on BETWEEN ? AND ? ORDER BY happened_on DESC, created_at DESC`, memberID, from, to)
	if err != nil {
		return nil, fmt.Errorf("growth notes: %w", err)
	}
	defer rows.Close()
	out := []GrowthItem{}
	for rows.Next() {
		it := GrowthItem{Source: "m", Origin: GrowthFromNote}
		if err := rows.Scan(&it.ID, &it.Kind, &it.Text, &it.On); err != nil {
			return nil, fmt.Errorf("scan growth note: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetGrowthGoal stores this quarter's goal (one per member and quarter).
func (s *SQLiteStore) SetGrowthGoal(ctx context.Context, memberID, title, body string) (Growth, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return Growth{}, err
	}
	now := s.now()
	key, _, _ := quarterOf(now)
	at := formatTime(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO growth_goals (id, member_id, quarter, title, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (member_id, quarter) DO UPDATE SET title = excluded.title, body = excluded.body, updated_at = excluded.updated_at`,
		NewID(now), memberID, key, title, body, at, at)
	if err != nil {
		return Growth{}, wrapErr("set growth goal", err)
	}
	return s.GetGrowth(ctx, memberID)
}

// AddGrowthNote stores a note the lead wrote (있었던 날 = 오늘).
func (s *SQLiteStore) AddGrowthNote(ctx context.Context, memberID string, in NewGrowthNote) (Growth, error) {
	if !ValidGrowthKind(in.Kind) {
		return Growth{}, invalid("growth.bad_kind")
	}
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return Growth{}, err
	}
	now := s.now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO growth_notes (id, member_id, kind, text, happened_on, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		NewID(now), memberID, in.Kind, in.Text, now.Format(time.DateOnly), formatTime(now))
	if err != nil {
		return Growth{}, wrapErr("add growth note", err)
	}
	return s.GetGrowth(ctx, memberID)
}

// DeleteGrowthNote removes one of the member's notes (ErrNotFound when there is none).
// 근거(evidence)는 여기서 지우지 않는다 — 사람 탭에서 '잘못 추출'로 뺀다.
func (s *SQLiteStore) DeleteGrowthNote(ctx context.Context, memberID, noteID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM growth_notes WHERE id = ? AND member_id = ?`, noteID, memberID)
	if err != nil {
		return wrapErr("delete growth note", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return wrapErr("delete growth note", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// dayOf is the YYYY-MM-DD part of a stored day or time.
func dayOf(v string) string {
	if len(v) >= 10 {
		return v[:10]
	}
	return v
}
