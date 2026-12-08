package signals

import (
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// stateDrop: two neighbouring known checks of one axis, at most MaxGapDays
// apart, moved Step or more levels toward the bad side. Checks further
// apart are never bridged (보간 없음). Ends when a later check is back at the
// earlier level or better, or a meeting is held on a later day. [추정] One
// signal per axis: the latest drop still open.
func stateDrop(v *view, p Params) []Signal {
	var out []Signal
	for _, axis := range StateAxes {
		known := knownChecks(axisChecks(v.effective, axis))
		for i := len(known) - 1; i >= 1; i-- {
			a, b := known[i-1], known[i]
			if daysBetween(a.ObservedAt, b.ObservedAt) > p.MaxGapDays || b.badness()-a.badness() < p.Step {
				continue
			}
			if recovered(known[i+1:], a) || meetingAfterDay(v.m.Meetings, b.ObservedAt) {
				continue
			}
			out = append(out, v.dropSignal(axis, a, b))
			break
		}
	}
	return out
}

func recovered(later []StateCheck, before StateCheck) bool {
	for _, c := range later {
		if c.badness() <= before.badness() {
			return true
		}
	}
	return false
}

func (v *view) dropSignal(axis StateAxis, a, b StateCheck) Signal {
	lines := []i18n.Msg{
		msg(i18n.Plural(daysBetween(a.ObservedAt, b.ObservedAt), "screen.signal.line.state_drop_one", "screen.signal.line.state_drop"), lbl("axis", axis.labelMsg()), arg("from", int(a.Level)), arg("to", int(b.Level)),
			day("from_date", a.ObservedAt), day("to_date", b.ObservedAt), arg("days", daysBetween(a.ObservedAt, b.ObservedAt))),
		a.line(), b.line(),
	}
	refs := Refs{Axis: string(axis), CheckIDs: []string{a.ID, b.ID}}
	lines = append(lines, v.nearbyEvents(addDays(a.ObservedAt, -nearbyDays), addDays(b.ObservedAt, nearbyDays), &refs)...)
	return v.newSignal(RuleStateDrop, msg("screen.signal.title.state_drop", lbl("axis", axis.labelMsg())), lines,
		nextStepPrepare, b.ObservedAt, refs)
}

// nearbyDays: "그 사이 ±7일의 사건" ([제안값]).
const nearbyDays = 7

// nearbyEvents lists interruptions, work past P90 and interventions within
// [from, to]. It states only that they fell in the same period.
func (v *view) nearbyEvents(from, to time.Time, refs *Refs) []i18n.Msg {
	var lines []i18n.Msg
	for _, in := range v.m.Interruptions {
		if overlapDays(dayOf(in.StartsOn), in.end(), from, to) > 0 {
			refs.InterruptionIDs = append(refs.InterruptionIDs, in.ID)
			lines = append(lines, indent(in.line()))
		}
	}
	for _, w := range v.m.Work {
		if w.Status == WorkDone && w.overP90() && inDays(w.FinishedAt, from, to) {
			refs.WorkItemIDs = append(refs.WorkItemIDs, w.ID)
			lines = append(lines, msg("screen.signal.line.nearby_late", arg("title", w.Title), day("finished", w.FinishedAt)))
		}
	}
	for _, iv := range v.m.Interventions {
		end := iv.EndedOn
		if end.IsZero() {
			end = v.now
		}
		if overlapDays(dayOf(iv.StartedOn), dayOf(end), from, to) > 0 {
			refs.InterventionIDs = append(refs.InterventionIDs, iv.ID)
			lines = append(lines, msg("screen.signal.line.nearby_action", arg("summary", iv.Summary), day("started", iv.StartedOn)))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	head := msg("screen.signal.line.nearby_head", day("from", from), day("to", to))
	return append([]i18n.Msg{head}, lines...)
}

func inDays(t, from, to time.Time) bool {
	d := dayOf(t)
	return !d.Before(dayOf(from)) && !d.After(dayOf(to))
}

// stateLowStreak: the latest N known checks of one axis are all bad (stress
// ≥4, others ≤2). A stale current value ('오래됨') is not used.
// Ends with one check that is not bad. The fingerprint holds the first N
// checks of the run, so a longer run of the same streak does not fire again.
func stateLowStreak(v *view, p Params) []Signal {
	var out []Signal
	for _, axis := range StateAxes {
		known := knownChecks(axisChecks(v.effective, axis))
		if len(known) == 0 || daysBetween(latestCheck(known).ObservedAt, v.now) > v.cfg.recencyDays() {
			continue
		}
		start := len(known)
		for start > 0 && known[start-1].isBad() {
			start--
		}
		run := known[start:]
		if len(run) < p.N {
			continue
		}
		out = append(out, v.lowStreakSignal(axis, run, p.N))
	}
	return out
}

func (v *view) lowStreakSignal(axis StateAxis, run []StateCheck, n int) Signal {
	titleKey := "screen.signal.title.low_streak_low"
	if axis.badHigh() {
		titleKey = "screen.signal.title.low_streak_high"
	}
	refs := Refs{Axis: string(axis)}
	for _, c := range run[:n] {
		refs.CheckIDs = append(refs.CheckIDs, c.ID)
	}
	var lines []i18n.Msg
	for _, c := range run {
		lines = append(lines, c.line())
	}
	lines = append(lines, v.openInterventionLines(&refs)...)
	if len(run) == 1 {
		titleKey += "_one"
	}
	title := msg(titleKey, lbl("axis", axis.labelMsg()), arg("count", len(run)))
	return v.newSignal(RuleStateLowStreak, title, lines, nextStepPrepare, run[n-1].ObservedAt, refs)
}

func (v *view) openInterventions() []Intervention {
	var out []Intervention
	for _, iv := range v.m.Interventions {
		if iv.openAt(v.now) {
			out = append(out, iv)
		}
	}
	return out
}

func (v *view) openInterventionLines(refs *Refs) []i18n.Msg {
	var lines []i18n.Msg
	for _, iv := range v.openInterventions() {
		refs.InterventionIDs = append(refs.InterventionIDs, iv.ID)
		lines = append(lines, msg("screen.signal.line.action_open", arg("summary", iv.Summary), day("started", iv.StartedOn)))
	}
	return lines
}

// stateStale: the last state check (any axis, '모름' included) is more than
// Days old and an intervention is open (조용한 신호). [추정] With no
// check at all the count starts at the earliest open intervention. Ends with
// one check.
func stateStale(v *view, p Params) []Signal {
	open := v.openInterventions()
	if len(open) == 0 {
		return nil
	}
	refs := Refs{}
	var ref time.Time
	var head i18n.Msg
	if len(v.effective) > 0 {
		last := latestCheck(v.effective)
		ref = last.ObservedAt
		refs.CheckIDs = []string{last.ID}
		head = lastCheckMsg(ref, daysBetween(ref, v.now))
	} else {
		for _, iv := range open {
			if ref.IsZero() || iv.StartedOn.Before(ref) {
				ref = iv.StartedOn
			}
		}
		head = msg("screen.signal.line.no_check_since_action", day("started", ref))
	}
	if daysBetween(ref, v.now) <= p.Days {
		return nil
	}
	lines := append([]i18n.Msg{head}, v.openInterventionLines(&refs)...)
	return []Signal{v.newSignal(RuleStateStale, msg("screen.signal.title.state_stale"), lines,
		msg("screen.signal.next.add_check"), addDays(ref, p.Days+1), refs)}
}

// lastCheckMsg: "마지막 상태 체크 2026-11-01 (30일 전)".
func lastCheckMsg(at time.Time, days int) i18n.Msg {
	return msg(i18n.Plural(days, "screen.signal.line.last_check_one", "screen.signal.line.last_check"), day("date", at), arg("days", days))
}
