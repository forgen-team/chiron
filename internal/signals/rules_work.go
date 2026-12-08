package signals

import (
	"math"
	"sort"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// delayStreak: the latest Count finished items (with a fixed forecast) all
// passed P90, or an in-progress item is past its P90 date. Ends when
// the next finished item lands inside P90 (the streak breaks) or the user
// marks it "다룸".
func delayStreak(v *view, p Params) []Signal {
	streak := finishedStreak(v.m.Work, p.Count)
	var overdue []WorkItem
	for _, w := range v.m.Work {
		if w.overdue(v.now) {
			overdue = append(overdue, w)
		}
	}
	if len(streak) == 0 && len(overdue) == 0 {
		return nil
	}
	var at time.Time
	var refs Refs
	var lines []i18n.Msg
	for _, w := range streak {
		at = maxTime(at, w.FinishedAt)
		refs.WorkItemIDs = append(refs.WorkItemIDs, w.ID)
		lines = append(lines, msg("screen.signal.line.finished_late", arg("title", w.Title),
			num1("p05", w.Forecast.P05Hours), num1("p95", w.Forecast.P95Hours), num1("actual", w.ActualHours), day("finished", w.FinishedAt)))
	}
	for _, w := range overdue {
		// The condition starts the day after the 90% date.
		at = maxTime(at, addDays(w.Forecast.P90Date, 1))
		refs.WorkItemIDs = append(refs.WorkItemIDs, w.ID)
		lines = append(lines, msg("screen.signal.line.overdue", arg("title", w.Title), day("p90", w.Forecast.P90Date)))
	}
	if v.m.acked(RuleDelayStreak, at) {
		return nil
	}
	ints, intLines := interruptionsBetween(v.m.Interruptions, workPeriodStart(streak, overdue), v.now)
	refs.InterruptionIDs = ints
	if len(ints) > 0 {
		lines = append([]i18n.Msg{msg("screen.signal.line.interruptions_first")}, append(intLines, lines...)...)
	}
	return []Signal{v.newSignal(RuleDelayStreak, msg("screen.signal.title.delay_streak"), lines,
		msg("screen.signal.next.delay_streak"), at, refs)}
}

// finishedStreak returns the latest count finished items, oldest first, when
// every one of them passed P90; otherwise nil. Items without a forecast are
// skipped.
func finishedStreak(work []WorkItem, count int) []WorkItem {
	var done []WorkItem
	for _, w := range work {
		if w.Status == WorkDone && w.Forecast != nil && !w.FinishedAt.IsZero() {
			done = append(done, w)
		}
	}
	sort.SliceStable(done, func(i, j int) bool {
		if !done[i].FinishedAt.Equal(done[j].FinishedAt) {
			return done[i].FinishedAt.After(done[j].FinishedAt)
		}
		return done[i].ID > done[j].ID
	})
	if len(done) < count {
		return nil
	}
	latest := done[:count]
	for _, w := range latest {
		if !w.overP90() {
			return nil
		}
	}
	out := make([]WorkItem, count)
	for i := range latest {
		out[count-1-i] = latest[i]
	}
	return out
}

// workPeriodStart is the earliest start (or finish, if no start) of the
// delayed items: the "같은 기간" for the interruption total.
func workPeriodStart(lists ...[]WorkItem) time.Time {
	var start time.Time
	for _, list := range lists {
		for _, w := range list {
			t := w.StartedAt
			if t.IsZero() {
				t = w.FinishedAt
			}
			if !t.IsZero() && (start.IsZero() || t.Before(start)) {
				start = t
			}
		}
	}
	return start
}

// interruptionsBetween lists interruptions overlapping [from, to] and a total
// line: leave in days, the rest in hours (Hours × covered days in range).
func interruptionsBetween(all []Interruption, from, to time.Time) ([]string, []i18n.Msg) {
	if from.IsZero() {
		return nil, nil
	}
	var ids []string
	var lines []i18n.Msg
	leaveDays, hours := 0, 0.0
	for _, in := range all {
		days := overlapDays(dayOf(in.StartsOn), in.end(), dayOf(from), dayOf(to))
		if days == 0 {
			continue
		}
		ids = append(ids, in.ID)
		lines = append(lines, in.line())
		if in.Kind == "leave" {
			leaveDays += days
		} else {
			hours += math.Max(0, in.Hours) * float64(days)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	total := msg(i18n.Plural(leaveDays, "screen.signal.line.interruptions_total_one", "screen.signal.line.interruptions_total"), arg("count", len(ids)), arg("leave_days", leaveDays), num1("hours", hours))
	return ids, append([]i18n.Msg{total}, lines...)
}

// overlapDays counts calendar days in both [aFrom, aTo] and [bFrom, bTo].
func overlapDays(aFrom, aTo, bFrom, bTo time.Time) int {
	from, to := maxTime(aFrom, bFrom), aTo
	if bTo.Before(to) {
		to = bTo
	}
	if to.Before(from) {
		return 0
	}
	return daysBetween(from, to) + 1
}

// MeetingGap is the no_meeting measure for one member: the last held meeting
// (or, before any, started_with_at), the days since and the limit
// cadence × Factor. Shared by the signal and 내 관리 돌아보기 so both use one rule.
type MeetingGap struct {
	LastMeetingID string    // "" before any meeting
	Ref           time.Time // last meeting's day, or started_with_at
	Elapsed       int       // days from Ref to now
	Limit         float64   // cadence × Factor
	Cadence       int
	Factor        float64
}

// HasMeeting reports a held meeting behind Ref.
func (g MeetingGap) HasMeeting() bool { return g.LastMeetingID != "" }

// MeetingOverdue reports days since the last meeting > cadence × Factor.
// Before any meeting, [추정] the count starts at started_with_at; with neither
// there is nothing to count from.
func MeetingOverdue(m MemberInput, p Params, now time.Time) (MeetingGap, bool) {
	last, ok := lastMeeting(m.Meetings)
	g := MeetingGap{Ref: last.HeldAt, Cadence: m.MeetingCadenceDays, Factor: p.Factor}
	if ok {
		g.LastMeetingID = last.ID
	} else {
		g.Ref = m.StartedWithAt
	}
	if g.Ref.IsZero() {
		return g, false
	}
	g.Limit = float64(m.MeetingCadenceDays) * p.Factor
	g.Elapsed = daysBetween(g.Ref, now)
	return g, float64(g.Elapsed) > g.Limit
}

// noMeeting: MeetingOverdue as a signal. Ends when a meeting is saved.
func noMeeting(v *view, p Params) []Signal {
	g, due := MeetingOverdue(*v.m, p, v.now)
	if !due {
		return nil
	}
	ref, elapsed, limit := g.Ref, g.Elapsed, g.Limit
	at := addDays(ref, int(math.Floor(limit))+1)
	rule := msg(meetingRuleKey(v.m.MeetingCadenceDays, limit), arg("cadence", v.m.MeetingCadenceDays), num1("factor", p.Factor), num1("limit", limit))
	var refs Refs
	var lines []i18n.Msg
	if g.HasMeeting() {
		refs.MeetingIDs = []string{g.LastMeetingID}
		lines = []i18n.Msg{msg(i18n.Plural(elapsed, "screen.signal.line.last_meeting_one", "screen.signal.line.last_meeting"), day("date", ref), arg("days", elapsed)), rule}
	} else {
		refs.Dates = []string{fmtDay(ref)}
		lines = []i18n.Msg{msg(i18n.Plural(elapsed, "screen.signal.line.no_meeting_yet_one", "screen.signal.line.no_meeting_yet"), arg("days", elapsed)), rule}
	}
	return []Signal{v.newSignal(RuleNoMeeting, msg("screen.signal.title.no_meeting"), lines, nextStepPrepare, at, refs)}
}

// meetingRuleKey picks the cadence line by its two day counts (English "1 day" vs "14 days").
func meetingRuleKey(cadence int, limit float64) string {
	limitOne := math.Round(limit*10) == 10 // the line shows limit with one decimal (num1)
	switch {
	case cadence == 1 && limitOne:
		return "screen.signal.line.meeting_rule_one_one"
	case cadence == 1:
		return "screen.signal.line.meeting_rule_one"
	case limitOne:
		return "screen.signal.line.meeting_rule_limit_one"
	}
	return "screen.signal.line.meeting_rule"
}

func lastMeeting(ms []Meeting) (Meeting, bool) {
	var last Meeting
	found := false
	for _, m := range ms {
		if m.HeldAt.IsZero() {
			continue
		}
		if !found || m.HeldAt.After(last.HeldAt) {
			last, found = m, true
		}
	}
	return last, found
}

// meetingAfterDay reports a meeting held on a calendar day after t's day.
// [추정] A meeting on the same day is the one the record came from (checks
// and evidence are entered in that meeting), so it does not end the signal.
func meetingAfterDay(ms []Meeting, t time.Time) bool {
	for _, m := range ms {
		if !m.HeldAt.IsZero() && dayOf(m.HeldAt).After(dayOf(t)) {
			return true
		}
	}
	return false
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
