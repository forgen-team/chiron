package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

// TodayView is the home ('오늘'). Everything is in member
// name order; nothing is ranked or scored.
type TodayView struct {
	Signals  []SignalView     `json:"signals"`  // at most signals.HomeMaxOpenPerMember per member
	More     []MoreSignals    `json:"more"`     // members with more open signals than shown
	Quiet    []QuietView      `json:"quiet"`    // 조용한 표시 (not signals)
	Archived []ArchivedNotice `json:"archived"` // 삭제 안내
	Planned  []PlannedMeeting `json:"planned"`  // 준비했지만 아직 기록 안 한 면담
	Coverage []CoverageRow    `json:"coverage"` // 축 채움 현황(글자만)
	// Candidates counts each active member's undecided evidence and state
	// candidates (오늘 ①); members with none are left out.
	Candidates []CandidateCount `json:"candidates"`
	// Waiting lists rehearsals that wait for the real result (오늘 ④).
	Waiting []WaitingRehearsal `json:"waiting"`
}

// CandidateCount is one member's undecided candidates by the source chip the
// review screen shows. A state candidate comes from a meeting, so it counts
// under Meeting.
type CandidateCount struct {
	MemberID   string          `json:"memberId"`
	MemberName string          `json:"memberName"`
	Total      int             `json:"total"`
	BySource   CandidateSource `json:"bySource"`
}

// CandidateSource holds the counts per chip: 면담·슬랙·연습·판단 점검.
type CandidateSource struct {
	Meeting   int `json:"meeting"`
	Slack     int `json:"slack"`
	Rehearsal int `json:"rehearsal"`
	Check     int `json:"check"`
}

func (c *CandidateSource) add(chip string, n int) {
	switch chip {
	case ChipMeeting:
		c.Meeting += n
	case ChipSlack:
		c.Slack += n
	case ChipRehearsal:
		c.Rehearsal += n
	case ChipCheck:
		c.Check += n
	}
}

// WaitingRehearsal is a rehearsal with branches and no outcome yet — the same
// condition as the waiting count of GET /v1/rehearsals.
type WaitingRehearsal struct {
	RehearsalID string `json:"rehearsalId"`
	MemberID    string `json:"memberId"`
	MemberName  string `json:"memberName"`
	Situation   string `json:"situation"`
	CreatedAt   string `json:"createdAt"`
}

// MoreSignals counts a member's open signals not shown on the home.
type MoreSignals struct {
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	Hidden     int    `json:"hidden"`
}

// QuietView is one O17 notice with the member's name.
type QuietView struct {
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	Text       string `json:"text"`
	// LastCheckAt and Days are null while the member has no state check at all.
	LastCheckAt *string `json:"lastCheckAt"`
	Days        *int    `json:"days"`
}

// PlannedMeeting is a meeting the prep screen made that has no record yet.
type PlannedMeeting struct {
	MeetingID  string  `json:"meetingId"`
	MemberID   string  `json:"memberId"`
	MemberName string  `json:"memberName"`
	Scheduled  *string `json:"scheduledAt"`
	CreatedAt  string  `json:"createdAt"`
	// CalendarStart·CalendarEnd: the linked 1:1 (019) when the meeting's day is that 1:1's day —
	// then the home shows it from the day before and asks for the record only after it ends.
	CalendarStart *string `json:"calendarStart,omitempty"`
	CalendarEnd   *string `json:"calendarEnd,omitempty"`
}

// CoverageRow is one member's trait axes as confidence words.
type CoverageRow struct {
	MemberID   string         `json:"memberId"`
	MemberName string         `json:"memberName"`
	Axes       []CoverageCell `json:"axes"`
}

// CoverageCell is one axis of a CoverageRow.
type CoverageCell struct {
	Key        string        `json:"key"`
	Label      string        `json:"label"`
	Confidence persona.Level `json:"confidence"`
}

// Today refreshes the signals and assembles the home. expandMember ("" =
// none) shows every open signal of that member instead of the first two.
func (s *SQLiteStore) Today(ctx context.Context, expandMember string) (TodayView, error) {
	v := TodayView{More: []MoreSignals{}, Quiet: []QuietView{}, Coverage: []CoverageRow{},
		Candidates: []CandidateCount{}, Waiting: []WaitingRehearsal{}}
	res, err := s.RefreshSignals(ctx)
	if err != nil {
		return v, err
	}
	open, err := s.OpenSignals(ctx)
	if err != nil {
		return v, err
	}
	v.Signals, v.More = capPerMember(open, expandMember)
	members, err := activeMembers(ctx, s.db)
	if err != nil {
		return v, err
	}
	names := map[string]string{}
	for _, m := range members {
		names[m.ID] = m.DisplayName
	}
	for _, q := range res.Quiet {
		v.Quiet = append(v.Quiet, quietView(q, names[q.MemberID]))
	}
	if v.Archived, err = s.ArchivedNotices(ctx); err != nil {
		return v, err
	}
	if v.Planned, err = s.plannedMeetings(ctx); err != nil {
		return v, err
	}
	if v.Coverage, err = s.coverage(ctx, members); err != nil {
		return v, err
	}
	if v.Candidates, err = s.candidateCounts(ctx, members); err != nil {
		return v, err
	}
	v.Waiting, err = s.waitingRehearsals(ctx)
	return v, err
}

func quietView(q signals.QuietNotice, name string) QuietView {
	v := QuietView{MemberID: q.MemberID, MemberName: name, Text: q.Text}
	if !q.LastCheckAt.IsZero() {
		at, days := formatTime(q.LastCheckAt), q.DaysSince
		v.LastCheckAt, v.Days = &at, &days
	}
	return v
}

// candidateCounts counts undecided candidates per active member, in the order
// of members (name order). Archived members are not counted.
func (s *SQLiteStore) candidateCounts(ctx context.Context, members []Member) ([]CandidateCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.member_id, `+candidateChipSQL+` AS chip, COUNT(*)
		FROM evidence_candidates c JOIN members m ON m.id = c.member_id
		WHERE c.state = ? AND m.archived_at IS NULL GROUP BY c.member_id, chip
		UNION ALL
		SELECT c.member_id, ?, COUNT(*)
		FROM state_candidates c JOIN members m ON m.id = c.member_id
		WHERE c.state = ? AND c.source_kind = 'meeting' AND m.archived_at IS NULL GROUP BY c.member_id`,
		CandidatePending, ChipMeeting, StateCandidatePending)
	if err != nil {
		return nil, fmt.Errorf("count candidates: %w", err)
	}
	defer rows.Close()
	byMember := map[string]*CandidateSource{}
	for rows.Next() {
		var memberID, chip string
		var n int
		if err := rows.Scan(&memberID, &chip, &n); err != nil {
			return nil, fmt.Errorf("scan candidate count: %w", err)
		}
		if byMember[memberID] == nil {
			byMember[memberID] = &CandidateSource{}
		}
		byMember[memberID].add(chip, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count candidates: %w", err)
	}
	out := []CandidateCount{}
	for _, m := range members {
		src := byMember[m.ID]
		if src == nil {
			continue
		}
		total := src.Meeting + src.Slack + src.Rehearsal + src.Check
		if total > 0 {
			out = append(out, CandidateCount{MemberID: m.ID, MemberName: m.DisplayName, Total: total, BySource: *src})
		}
	}
	return out, nil
}

func (s *SQLiteStore) waitingRehearsals(ctx context.Context) ([]WaitingRehearsal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.member_id, m.display_name, r.situation, r.created_at
		FROM rehearsals r JOIN members m ON m.id = r.member_id
		WHERE m.archived_at IS NULL AND r.outcome_at IS NULL
		  AND EXISTS (SELECT 1 FROM rehearsal_branches b WHERE b.rehearsal_id = r.id)
		ORDER BY m.display_name, m.id, r.created_at, r.id`)
	if err != nil {
		return nil, fmt.Errorf("list waiting rehearsals: %w", err)
	}
	defer rows.Close()
	out := []WaitingRehearsal{}
	for rows.Next() {
		var w WaitingRehearsal
		if err := rows.Scan(&w.RehearsalID, &w.MemberID, &w.MemberName, &w.Situation, &w.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan waiting rehearsal: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// capPerMember keeps the first HomeMaxOpenPerMember signals of each member
// (알림 피로 방지) and counts the rest.
func capPerMember(open []SignalView, expand string) ([]SignalView, []MoreSignals) {
	shown := []SignalView{}
	more := []MoreSignals{}
	count := map[string]int{}
	for _, sv := range open {
		count[sv.MemberID]++
		if count[sv.MemberID] <= signals.HomeMaxOpenPerMember || sv.MemberID == expand {
			shown = append(shown, sv)
			continue
		}
		if n := len(more); n > 0 && more[n-1].MemberID == sv.MemberID {
			more[n-1].Hidden++
			continue
		}
		more = append(more, MoreSignals{MemberID: sv.MemberID, MemberName: sv.MemberName, Hidden: 1})
	}
	return shown, more
}

// untouchedPlannedSQL is true for a planned meeting (alias mt) the user has not
// touched: no day, no calendar 1:1, no note, and only the engine's picks with
// nothing asked or written. Opening a member's next 1:1 makes one (the first
// selection), so it is not yet a 1:1 to record — it stays out of the planned
// list (Today's unrecorded/upcoming and Reflect) until the user sets a day,
// adds an item or writes something.
const untouchedPlannedSQL = `(mt.scheduled_at IS NULL AND mt.held_at IS NULL AND mt.calendar_day IS NULL
		AND COALESCE(mt.raw_note, '') = ''
		AND NOT EXISTS (SELECT 1 FROM calendar_events ce WHERE ce.meeting_id = mt.id)
		AND NOT EXISTS (SELECT 1 FROM meeting_items it WHERE it.meeting_id = mt.id
			AND (it.picked_by <> 'engine' OR it.outcome IS NOT NULL OR COALESCE(it.answer_note, '') <> '')))`

func (s *SQLiteStore) plannedMeetings(ctx context.Context) ([]PlannedMeeting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT mt.id, mt.member_id, m.display_name, mt.scheduled_at, mt.created_at,
		(SELECT e.start_at || '|' || e.end_at FROM calendar_events e WHERE e.meeting_id = mt.id ORDER BY e.start_at LIMIT 1)
		FROM meetings mt JOIN members m ON m.id = mt.member_id
		WHERE mt.status = 'planned' AND m.archived_at IS NULL AND NOT `+untouchedPlannedSQL+`
		ORDER BY m.display_name, m.id, mt.created_at`)
	if err != nil {
		return nil, fmt.Errorf("list planned meetings: %w", err)
	}
	defer rows.Close()
	out := []PlannedMeeting{}
	for rows.Next() {
		var p PlannedMeeting
		var linked sql.NullString
		if err := rows.Scan(&p.MeetingID, &p.MemberID, &p.MemberName, &p.Scheduled, &p.CreatedAt, &linked); err != nil {
			return nil, fmt.Errorf("scan planned meeting: %w", err)
		}
		if start, end, ok := strings.Cut(linked.String, "|"); ok && p.Scheduled != nil {
			if t, err := time.Parse(TimeLayout, start); err == nil && scheduledDay(*p.Scheduled) == seoulDay(t) {
				p.CalendarStart, p.CalendarEnd = &start, &end
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) coverage(ctx context.Context, members []Member) ([]CoverageRow, error) {
	out := []CoverageRow{}
	for _, m := range members {
		axes, err := s.MemberProfile(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		row := CoverageRow{MemberID: m.ID, MemberName: m.DisplayName, Axes: []CoverageCell{}}
		for _, a := range axes {
			row.Axes = append(row.Axes, CoverageCell{Key: a.Key, Label: a.Label, Confidence: a.Confidence})
		}
		out = append(out, row)
	}
	return out, nil
}
