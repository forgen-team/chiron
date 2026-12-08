package signals

import (
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// conflictRise: in the last WindowDays at least Count hypotheses newly became
// '충돌', or more axes are in conflict now than WindowDays ago. A
// conflict stops counting once a later meeting asked its axis ("면담에서
// 해당 축을 물음"); fewer conflict axes end the second condition by itself.
func conflictRise(v *view, p Params) []Signal {
	start := v.now.AddDate(0, 0, -p.WindowDays)
	var active, fresh []ConflictSpan
	for _, c := range v.m.Conflicts {
		if !c.activeAt(v.now) || askedAfter(v.m.Meetings, c.AxisKey, c.Since) {
			continue
		}
		active = append(active, c)
		if c.Since.After(start) {
			fresh = append(fresh, c)
		}
	}
	before := conflictAxes(v.m.Conflicts, start)
	now := conflictAxesOf(active)
	shown := fresh
	var lines []i18n.Msg
	switch {
	case len(fresh) >= p.Count:
		lines = append(lines, msg(i18n.Plural(p.WindowDays, "screen.signal.line.conflict_fresh_one", "screen.signal.line.conflict_fresh"), arg("days", p.WindowDays), arg("count", len(fresh))))
	case now > before:
		shown = active
		lines = append(lines, msg(i18n.Plural(p.WindowDays, "screen.signal.line.conflict_axes_one", "screen.signal.line.conflict_axes"), arg("before", before), arg("now", now), arg("days", p.WindowDays)))
	default:
		return nil
	}
	sort.SliceStable(shown, func(i, j int) bool { return shown[i].Since.Before(shown[j].Since) })
	var refs Refs
	var at time.Time
	for _, c := range shown {
		refs.HypothesisIDs = append(refs.HypothesisIDs, c.HypothesisID)
		at = maxTime(at, c.Since)
		lines = append(lines, c.lines()...)
	}
	return []Signal{v.newSignal(RuleConflictRise, msg("screen.signal.title.conflict_rise"), lines,
		msg("screen.signal.next.conflict_rise"), at, refs)}
}

func (c ConflictSpan) lines() []i18n.Msg {
	kind := msg("screen.signal.word.conflict")
	if c.SayDo {
		kind = msg("screen.signal.word.say_do_conflict")
	}
	out := []i18n.Msg{msg("screen.signal.line.conflict", arg("statement", c.Statement), arg("axis", c.AxisKey), day("since", c.Since), lbl("kind", kind))}
	if c.SupportQuote != "" {
		out = append(out, msg("screen.signal.line.support", arg("quote", c.SupportQuote)))
	}
	if c.ContradictQuote != "" {
		out = append(out, msg("screen.signal.line.contradict", arg("quote", c.ContradictQuote)))
	}
	return out
}

// conflictAxes counts distinct axes in conflict at t.
func conflictAxes(all []ConflictSpan, t time.Time) int {
	var at []ConflictSpan
	for _, c := range all {
		if c.activeAt(t) {
			at = append(at, c)
		}
	}
	return conflictAxesOf(at)
}

func conflictAxesOf(cs []ConflictSpan) int {
	axes := map[string]bool{}
	for _, c := range cs {
		axes[c.AxisKey] = true
	}
	return len(axes)
}

func askedAfter(ms []Meeting, axis string, since time.Time) bool {
	for _, m := range ms {
		if !m.HeldAt.After(since) {
			continue
		}
		for _, a := range m.AskedAxes {
			if a == axis {
				return true
			}
		}
	}
	return false
}

// stressNew: at least Count new G1 (행동) evidence on stress_signs approved in
// the last WindowDays. [추정] "최근 14일 안" = approved 0..13 calendar
// days ago. Ends with a meeting on a later day or the user's "확인함".
func stressNew(v *view, p Params) []Signal {
	var fresh []Evidence
	var at time.Time
	for _, e := range v.m.Evidence {
		if e.AxisKey != AxisStressSigns || e.Grade != GradeObserved || e.Excluded || e.ApprovedAt.IsZero() {
			continue
		}
		if age := daysBetween(e.ApprovedAt, v.now); age < 0 || age >= p.WindowDays {
			continue
		}
		fresh = append(fresh, e)
		at = maxTime(at, e.ApprovedAt)
	}
	if len(fresh) < p.Count || meetingAfterDay(v.m.Meetings, at) || v.m.acked(RuleStressNew, at) {
		return nil
	}
	sort.SliceStable(fresh, func(i, j int) bool { return fresh[i].ObservedAt.Before(fresh[j].ObservedAt) })
	var refs Refs
	var lines []i18n.Msg
	for _, e := range fresh {
		refs.EvidenceIDs = append(refs.EvidenceIDs, e.ID)
		lines = append(lines, msg("screen.signal.line.stress_seen", day("date", e.ObservedAt), arg("quote", e.Quote)))
		if s, ok := matchOwnSign(v.m.OwnSigns, e); ok {
			refs.HypothesisIDs = append(refs.HypothesisIDs, s.HypothesisID)
			lines = append(lines, msg("screen.signal.line.own_sign", arg("statement", s.Statement)))
		}
	}
	return []Signal{v.newSignal(RuleStressNew, msg("screen.signal.title.stress_new"), lines,
		nextStepPrepare, at, refs)}
}

// matchOwnSign: [추정] same situation tag or same behavior text (trimmed,
// case-insensitive). Situation tags are user-picked, so exact match is the
// rule-based reading of "situation/behavior 가 맞으면"; no fuzzy text match.
func matchOwnSign(signs []OwnSign, e Evidence) (OwnSign, bool) {
	same := func(a, b string) bool {
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		return a != "" && strings.EqualFold(a, b)
	}
	for _, s := range signs {
		if same(s.Situation, e.Situation) || same(s.Behavior, e.Behavior) {
			return s, true
		}
	}
	return OwnSign{}, false
}
