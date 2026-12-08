package store

import (
	"context"
	"fmt"
	"time"
)

// WeekView is GET /v1/week (이번 주 홈).
type WeekView struct {
	Today     string         `json:"today"` // YYYY-MM-DD (Asia/Seoul)
	Care      []CareItem     `json:"care"`
	OneOnOnes []WeekOneOnOne `json:"oneOnOnes"`
	// Tracked: 약속 따라가기 — unfinished promises whose issue or PR moved in the last
	// 7 days, or that look done (완료 후보). Its length is the 맥 알림's '바뀐 약속'.
	Tracked []Promise `json:"tracked"`
	// Mine: 내가 할 것 — the lead's unfinished promises, nearest date first.
	Mine []Promise `json:"mine"`
	// Overdue counts every promise past its date (both owners).
	Overdue int `json:"overdue"`
	// Confirm: 확인할 것 — undecided evidence and state candidates per member (옛 오늘 ①).
	Confirm []CandidateCount `json:"confirm"`
	Team    []WeekTeamRow    `json:"team"`
	Heat    WeekHeat         `json:"heat"`
}

// WeekOneOnOne is one line of 오늘 1:1: a planned 1:1 for today, or one held today.
type WeekOneOnOne struct {
	MemberID     string  `json:"memberId"`
	MemberName   string  `json:"memberName"`
	MeetingID    string  `json:"meetingId"`
	Time         *string `json:"time"` // "14:00" from the linked calendar 1:1
	Held         bool    `json:"held"`
	Topics       int     `json:"topics"`       // 이야기할 것
	Learn        int     `json:"learn"`        // 알아 갈 것(준비의 질문·관찰)
	OpenPromises int     `json:"openPromises"` // 열린 약속
}

// Flow cells of 팀 한눈에 (준비 · 진행 · 후속 · 근거).
const (
	FlowDone = "done"
	FlowLate = "late"
	FlowNow  = "now"
)

const followLateDays = 7

// WeekTeamRow is one member of 팀 한눈에 (이름순). The web adds the label chips
// and the behaviour line from the portrait summaries.
type WeekTeamRow struct {
	MemberID      string  `json:"memberId"`
	MemberName    string  `json:"memberName"`
	LastMeetingAt *string `json:"lastMeetingAt"`
	DaysSince     *int    `json:"daysSince"`
	CadenceDays   int     `json:"cadenceDays"`
	// Late: the last 1:1 is older than the member's own cadence × 1.5 (the no_meeting line).
	Late          bool    `json:"late"`
	NextMeetingAt *string `json:"nextMeetingAt"`
	// 1:1 화면(/oos)이 쓰는 것: 마지막·다음 1:1 의 면담 id(없으면 nil), 다음 1:1 의 캘린더 시각("14:00"),
	// 다음 1:1 준비에 담긴 이야기할 것·알아 갈 것 수(준비 상태).
	LastMeetingID   *string   `json:"lastMeetingId"`
	NextMeetingID   *string   `json:"nextMeetingId"`
	NextMeetingTime *string   `json:"nextMeetingTime"`
	NextTopics      int       `json:"nextTopics"`
	NextLearn       int       `json:"nextLearn"`
	Flow            [4]string `json:"flow"` // done | late | now | ""
	OpenPromises    int       `json:"openPromises"`
	Signals         int       `json:"signals"`
}

// Week assembles 이번 주. It refreshes the signals first, like the old home.
func (s *SQLiteStore) Week(ctx context.Context) (WeekView, error) {
	if _, err := s.RefreshSignals(ctx); err != nil {
		return WeekView{}, err
	}
	in, err := s.weekInputs(ctx)
	if err != nil {
		return WeekView{}, err
	}
	v := WeekView{Today: in.today, Care: careItems(in)}
	v.Tracked, v.Mine, v.Overdue = promiseLists(in.promises, in.now)
	if v.OneOnOnes, err = s.weekOneOnOnes(ctx, in); err != nil {
		return v, err
	}
	if v.Confirm, err = s.candidateCounts(ctx, in.members); err != nil {
		return v, err
	}
	if v.Team, err = s.weekTeam(ctx, in); err != nil {
		return v, err
	}
	v.Heat, err = s.weekHeat(ctx, in)
	return v, err
}

func promiseLists(all []Promise, now time.Time) (tracked, mine []Promise, overdue int) {
	tracked, mine = []Promise{}, []Promise{}
	since := formatTime(now.AddDate(0, 0, -trackedDays))
	for _, p := range all {
		if p.State == PromiseStateLate {
			overdue++
		}
		if p.State == PromiseStateDone {
			continue
		}
		if p.Owner == PromiseLead {
			mine = append(mine, p)
		}
		if p.Link != nil && (p.State == PromiseStateCandidate || (p.Link.CheckedAt != nil && *p.Link.CheckedAt >= since)) {
			tracked = append(tracked, p)
		}
	}
	return tracked, mine, overdue
}

func openPromiseCount(all []Promise) map[string]int {
	out := map[string]int{}
	for _, p := range all {
		if p.State != PromiseStateDone {
			out[p.MemberID]++
		}
	}
	return out
}

// weekOneOnOnes lists today's planned 1:1s (by time, then name) and then the 1:1s held today.
func (s *SQLiteStore) weekOneOnOnes(ctx context.Context, in weekInputs) ([]WeekOneOnOne, error) {
	open := openPromiseCount(in.promises)
	planned, held := []WeekOneOnOne{}, []WeekOneOnOne{}
	for _, m := range in.members {
		mm := in.meets[m.ID]
		if mm.plannedDay != nil && *mm.plannedDay == in.today {
			o := WeekOneOnOne{MemberID: m.ID, MemberName: m.DisplayName, MeetingID: mm.plannedID, Time: mm.plannedTime(), OpenPromises: open[m.ID]}
			var err error
			if o.Topics, o.Learn, err = s.agendaCounts(ctx, mm.plannedID); err != nil {
				return nil, err
			}
			planned = append(planned, o)
		}
		if mm.lastDay != nil && *mm.lastDay == in.today {
			held = append(held, WeekOneOnOne{MemberID: m.ID, MemberName: m.DisplayName, MeetingID: mm.lastID, Held: true, OpenPromises: open[m.ID]})
		}
	}
	sortByTime(planned)
	return append(planned, held...), nil
}

// agendaCounts counts a planned 1:1's 이야기할 것 (topics) and 알아 갈 것 (prep questions · observations).
func (s *SQLiteStore) agendaCounts(ctx context.Context, meetingID string) (topics, learn int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM meeting_topics WHERE meeting_id = ? AND removed_at IS NULL),
		(SELECT COUNT(*) FROM meeting_items WHERE meeting_id = ?)`, meetingID, meetingID).Scan(&topics, &learn)
	if err != nil {
		return 0, 0, fmt.Errorf("count 1:1 agenda: %w", err)
	}
	return topics, learn, nil
}

// sortByTime puts timed 1:1s first, earliest first; the rest keep name order.
func sortByTime(list []WeekOneOnOne) {
	key := func(o WeekOneOnOne) string {
		if o.Time == nil {
			return "~"
		}
		return *o.Time
	}
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && key(list[j]) < key(list[j-1]); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func (s *SQLiteStore) weekTeam(ctx context.Context, in weekInputs) ([]WeekTeamRow, error) {
	open := openPromiseCount(in.promises)
	sigs := map[string]int{}
	for _, sv := range in.open {
		sigs[sv.MemberID]++
	}
	out := []WeekTeamRow{}
	for _, m := range in.members {
		mm := in.meets[m.ID]
		row := WeekTeamRow{MemberID: m.ID, MemberName: m.DisplayName, LastMeetingAt: mm.lastDay, CadenceDays: m.MeetingCadenceDays,
			NextMeetingAt: mm.plannedDay, OpenPromises: open[m.ID], Signals: sigs[m.ID]}
		if mm.lastDay != nil {
			d := daysBetween(*mm.lastDay, in.today)
			row.DaysSince = &d
			row.Late = float64(d) > float64(m.MeetingCadenceDays)*1.5
		}
		if mm.lastID != "" {
			row.LastMeetingID = &mm.lastID
		}
		if mm.plannedID != "" {
			row.NextMeetingID, row.NextMeetingTime = &mm.plannedID, mm.plannedTime()
			var err error
			if row.NextTopics, row.NextLearn, err = s.agendaCounts(ctx, mm.plannedID); err != nil {
				return nil, err
			}
		}
		pending, err := pendingOf(ctx, s, mm.lastID)
		if err != nil {
			return nil, err
		}
		row.Flow = flowOf(mm, pending, in.today, row.Late)
		out = append(out, row)
	}
	return out, nil
}

// pendingOf counts the undecided candidates (evidence + state) a 1:1 left.
func pendingOf(ctx context.Context, s *SQLiteStore, meetingID string) (int, error) {
	if meetingID == "" {
		return 0, nil
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM evidence_candidates WHERE source_kind = 'meeting' AND source_id = ? AND state = ?) +
		(SELECT COUNT(*) FROM state_candidates WHERE source_kind = 'meeting' AND source_id = ? AND state = ?)`,
		meetingID, CandidatePending, meetingID, StateCandidatePending).Scan(&n)
	return n, wrapErr("count 1:1 candidates", err)
}

// flowOf reads where a member's 1:1 cycle is. While the last 1:1 still has its
// 후속 or 근거 open, that cycle shows (후속 늦음 after 7 days). Once it is all
// done: a 1:1 planned for today or earlier starts the next 준비; a last 1:1 past
// cadence × 1.5 makes 준비 late; otherwise the finished cycle shows.
func flowOf(mm memberMeet, pending int, today string, late bool) [4]string {
	recorded := mm.lastStatus == MeetingRecorded
	if mm.lastID != "" && (!recorded || pending > 0) {
		f := [4]string{FlowDone, FlowDone, FlowNow, ""}
		switch {
		case recorded:
			f[2] = FlowDone
		case mm.lastDay != nil && daysBetween(*mm.lastDay, today) > followLateDays:
			f[2] = FlowLate
		}
		if pending > 0 {
			f[3] = FlowNow
		}
		return f
	}
	switch {
	case mm.lastID == "" || (mm.plannedDay != nil && *mm.plannedDay <= today):
		return [4]string{FlowNow, "", "", ""}
	case late:
		return [4]string{FlowLate, "", "", ""}
	default:
		return [4]string{FlowDone, FlowDone, FlowDone, FlowDone}
	}
}

// daysBetween counts calendar days from a to b (YYYY-MM-DD); bad values read as 0.
func daysBetween(a, b string) int {
	ta, errA := time.Parse(time.DateOnly, a)
	tb, errB := time.Parse(time.DateOnly, b)
	if errA != nil || errB != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}
