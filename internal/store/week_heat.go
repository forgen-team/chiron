package store

import (
	"context"
	"fmt"
	"time"
)

// WeekHeat is 지난 4주: the weekdays from the Monday three weeks back to this
// Friday, one row per member (이름순) with the day's activity by source.
// Counts are only for drawing each member's own bars — never compared across members.
type WeekHeat struct {
	Days []string      `json:"days"` // YYYY-MM-DD, weekdays only (20)
	Rows []WeekHeatRow `json:"rows"`
}

// WeekHeatRow is one member's cells, aligned with WeekHeat.Days.
type WeekHeatRow struct {
	MemberID   string         `json:"memberId"`
	MemberName string         `json:"memberName"`
	Cells      []WeekHeatCell `json:"cells"`
}

// WeekHeatCell is one day: Slack posts, GitHub and Jira events, a held 1:1,
// a promise due that day (missed = not done by then), and days before the
// member started with you.
type WeekHeatCell struct {
	Slack    int  `json:"s"`
	GitHub   int  `json:"g"`
	Jira     int  `json:"j"`
	OneOnOne bool `json:"oneOnOne"`
	Due      bool `json:"due"`
	Missed   bool `json:"missed"`
	Before   bool `json:"before"`
}

const heatWeeks = 4

// heatDays lists the weekdays of the four weeks that end with today's week.
func heatDays(today string) []string {
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return []string{}
	}
	monday := t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
	start := monday.AddDate(0, 0, -7*(heatWeeks-1))
	out := []string{}
	for i := 0; i < 7*heatWeeks; i++ {
		d := start.AddDate(0, 0, i)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, d.Format(time.DateOnly))
		}
	}
	return out
}

type heatGrid map[string]map[string]*WeekHeatCell // member → day → cell

func (g heatGrid) cell(member, day string) *WeekHeatCell {
	if g[member] == nil {
		return nil
	}
	return g[member][day]
}

func (s *SQLiteStore) weekHeat(ctx context.Context, in weekInputs) (WeekHeat, error) {
	days := heatDays(in.today)
	h := WeekHeat{Days: days, Rows: []WeekHeatRow{}}
	if len(days) == 0 {
		return h, nil
	}
	grid := heatGrid{}
	for _, m := range in.members {
		grid[m.ID] = map[string]*WeekHeatCell{}
		for _, d := range days {
			grid[m.ID][d] = &WeekHeatCell{Before: m.StartedWithAt != nil && scheduledDay(*m.StartedWithAt) > d}
		}
	}
	from, to := days[0], days[len(days)-1]
	if err := s.heatCounts(ctx, grid, from, to); err != nil {
		return h, err
	}
	heatPromises(grid, in.promises, in.today)
	for _, m := range in.members {
		row := WeekHeatRow{MemberID: m.ID, MemberName: m.DisplayName, Cells: make([]WeekHeatCell, 0, len(days))}
		for _, d := range days {
			row.Cells = append(row.Cells, *grid[m.ID][d])
		}
		h.Rows = append(h.Rows, row)
	}
	return h, nil
}

// heatCounts fills Slack posts (activity_daily), GitHub·Jira events (by Seoul day) and held 1:1s.
func (s *SQLiteStore) heatCounts(ctx context.Context, grid heatGrid, from, to string) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT member_id, 's', day, posts FROM activity_daily WHERE day BETWEEN ? AND ?
		UNION ALL
		SELECT member_id, source, date(at, '+9 hours') AS d, COUNT(*) FROM activity_events
			WHERE date(at, '+9 hours') BETWEEN ? AND ? GROUP BY member_id, source, d
		UNION ALL
		SELECT member_id, 'm', substr(held_at, 1, 10), COUNT(*) FROM meetings
			WHERE status IN ('held', 'recorded') AND held_at IS NOT NULL AND substr(held_at, 1, 10) BETWEEN ? AND ?
			GROUP BY member_id, substr(held_at, 1, 10)`, from, to, from, to, from, to)
	if err != nil {
		return fmt.Errorf("heat counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var member, src, day string
		var n int
		if err := rows.Scan(&member, &src, &day, &n); err != nil {
			return fmt.Errorf("scan heat count: %w", err)
		}
		c := grid.cell(member, day)
		if c == nil {
			continue
		}
		switch src {
		case "s":
			c.Slack += n
		case LinkGitHub:
			c.GitHub += n
		case LinkJira:
			c.Jira += n
		case "m":
			c.OneOnOne = true
		}
	}
	return rows.Err()
}

// heatPromises marks each promise's due day: missed when it was not done by then.
func heatPromises(grid heatGrid, promises []Promise, today string) {
	for _, p := range promises {
		if p.DueOn == nil {
			continue
		}
		c := grid.cell(p.MemberID, *p.DueOn)
		if c == nil {
			continue
		}
		missed := (p.Status != PromiseDone && *p.DueOn < today) || (p.DoneAt != nil && seoulDay(parseStoredTime(*p.DoneAt)) > *p.DueOn)
		if missed {
			c.Missed = true
		} else {
			c.Due = true
		}
	}
}
