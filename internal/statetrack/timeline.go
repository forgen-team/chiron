// Package statetrack builds the state timeline (trend line,
// EWMA, turning points with the ±7-day linked items) and the intervention
// side-by-side view. It is pure: callers pass the stored checks and
// events plus the clock.
//
// Guardrails: only confirmed, non-excluded, latest checks are used
// (signals.Effective); nothing is interpolated across gaps; members are
// never compared; linked items only say they fell in the same period.
package statetrack

import (
	"math"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// [제안값] numbers.
const (
	EWMAHalfLifeDays   = 14.0 // 보조선 EWMA 반감기 14일
	GapBreakDays       = 30   // 체크 사이 30일 넘으면 선을 끊는다
	StepTurnLevels     = 2    // 변곡점 (가): 이웃한 두 체크 차이 ≥ 2단계
	StepTurnMaxGapDays = 21   // 변곡점 (가): 간격 ≤ 21일
	EWMATurnWindowDays = 21   // 변곡점 (나): EWMA 21일 변화량
	EWMATurnLevels     = 1.5  // 변곡점 (나): ≥ 1.5
	LinkDays           = 7    // 변곡점 ±7일 연결 항목
)

// Point is one known check on the chart.
type Point struct {
	CheckID string    `json:"checkId"`
	At      time.Time `json:"at"`
	Level   int       `json:"level"`
}

// EPoint is the EWMA value right after a check.
type EPoint struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

// Segment is one unbroken run: checks at most GapBreakDays apart. A segment
// of one check is a dot without a line.
type Segment struct {
	Points []Point  `json:"points"`
	EWMA   []EPoint `json:"ewma"`
}

// Series is one state axis. Unknown lists the '모름' checks (shown as marks,
// never as values). TrendLine is false with fewer than two known checks.
type Series struct {
	Axis      string    `json:"axis"`
	Label     string    `json:"label"`
	Segments  []Segment `json:"segments"`
	Unknown   []Point   `json:"unknown"`
	TrendLine bool      `json:"trendLine"`
}

// Event is something that happened to the member, for the ±7-day links:
// evidence, interruption, work_over_p90, intervention, meeting.
type Event struct {
	Kind    string    `json:"kind"`
	ID      string    `json:"id"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Text    string    `json:"text"`
	AxisKey string    `json:"axisKey,omitempty"`
}

// Turn is a turning point. Kind is "step" (가) or "ewma" (나).
type Turn struct {
	Axis   string    `json:"axis"`
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Linked []Event   `json:"linked"`
}

// Timeline is the whole screen content for one member and period.
type Timeline struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Series []Series  `json:"series"`
	Turns  []Turn    `json:"turns"`
	Events []Event   `json:"events"`
	Notice string    `json:"notice"`
}

// Build makes the timeline of [now − days, now]. The EWMA runs over every
// earlier check of a segment so the first visible value is warm.
func Build(checks []signals.StateCheck, events []Event, now time.Time, days int) Timeline {
	from := dayOf(now).AddDate(0, 0, -days)
	to := dayOf(now)
	tl := Timeline{From: from, To: to, Series: []Series{}, Turns: []Turn{}, Events: within(events, from, to), Notice: i18n.T(TimelineNoticeKey)}
	eff := signals.Effective(checks)
	for _, axis := range signals.StateAxes {
		s, turns := axisSeries(eff, axis, events, from, to)
		tl.Series = append(tl.Series, s)
		tl.Turns = append(tl.Turns, turns...)
	}
	return tl
}

func axisSeries(eff []signals.StateCheck, axis signals.StateAxis, events []Event, from, to time.Time) (Series, []Turn) {
	s := Series{Axis: string(axis), Label: axis.Label(), Segments: []Segment{}, Unknown: []Point{}}
	var known []Point
	for _, c := range eff {
		if c.Axis != axis {
			continue
		}
		p := Point{CheckID: c.ID, At: dayOf(c.ObservedAt), Level: int(c.Level)}
		if !c.Known() {
			if inRange(p.At, from, to) {
				s.Unknown = append(s.Unknown, p)
			}
			continue
		}
		known = append(known, p)
	}
	s.TrendLine = len(known) >= 2
	var turns []Turn
	for _, seg := range splitSegments(known) {
		seg.EWMA = ewma(seg.Points)
		turns = append(turns, segmentTurns(axis, seg, events, from, to)...)
		if visible := crop(seg, from, to); len(visible.Points) > 0 {
			s.Segments = append(s.Segments, visible)
		}
	}
	return s, turns
}

// splitSegments cuts the known checks where two neighbours are more than
// GapBreakDays apart (보간 안 함).
func splitSegments(known []Point) []Segment {
	var out []Segment
	var cur []Point
	for i, p := range known {
		if i > 0 && daysBetween(known[i-1].At, p.At) > GapBreakDays {
			out = append(out, Segment{Points: cur})
			cur = nil
		}
		cur = append(cur, p)
	}
	if len(cur) > 0 {
		out = append(out, Segment{Points: cur})
	}
	return out
}

// ewma is the irregular-interval exponentially weighted mean: each check
// pulls the line by α = 1 − 0.5^(Δdays/half-life). [추정] The first check
// of a segment starts the line at its own value; checks on the same day
// pull with α = 0 except the first (they share the day's value).
func ewma(points []Point) []EPoint {
	out := make([]EPoint, 0, len(points))
	var e float64
	for i, p := range points {
		if i == 0 {
			e = float64(p.Level)
		} else {
			gap := float64(daysBetween(points[i-1].At, p.At))
			alpha := 1 - math.Pow(0.5, gap/EWMAHalfLifeDays)
			if gap == 0 {
				alpha = 0.5 // [추정] same-day checks average with the day's line
			}
			e += alpha * (float64(p.Level) - e)
		}
		out = append(out, EPoint{At: p.At, Value: math.Round(e*100) / 100})
	}
	return out
}

// valueAt is the EWMA as of day t (a step function between checks); false
// before the segment starts.
func valueAt(e []EPoint, t time.Time) (float64, bool) {
	v, ok := 0.0, false
	for _, p := range e {
		if p.At.After(t) {
			break
		}
		v, ok = p.Value, true
	}
	return v, ok
}

func segmentTurns(axis signals.StateAxis, seg Segment, events []Event, from, to time.Time) []Turn {
	var out []Turn
	for i, p := range seg.Points {
		if !inRange(p.At, from, to) {
			continue
		}
		if t, ok := stepTurn(axis, seg.Points, i); ok {
			out = append(out, link(t, events))
			continue
		}
		if t, ok := ewmaTurn(axis, seg.EWMA, i); ok {
			out = append(out, link(t, events))
		}
	}
	return out
}

func stepTurn(axis signals.StateAxis, pts []Point, i int) (Turn, bool) {
	if i == 0 {
		return Turn{}, false
	}
	a, b := pts[i-1], pts[i]
	diff := b.Level - a.Level
	if abs(diff) < StepTurnLevels || daysBetween(a.At, b.At) > StepTurnMaxGapDays {
		return Turn{}, false
	}
	gap := daysBetween(a.At, b.At)
	text := i18n.T(i18n.Plural(gap, "screen.state.step_turn_one", "screen.state.step_turn"), axis.Label(), a.Level, b.Level, abs(diff), arrow(diff), gap)
	return Turn{Axis: string(axis), At: b.At, Kind: "step", Text: text}, true
}

func ewmaTurn(axis signals.StateAxis, e []EPoint, i int) (Turn, bool) {
	cur := e[i]
	before, ok := valueAt(e, cur.At.AddDate(0, 0, -EWMATurnWindowDays))
	if !ok {
		return Turn{}, false
	}
	diff := cur.Value - before
	if math.Abs(diff) < EWMATurnLevels-1e-9 {
		return Turn{}, false
	}
	text := i18n.T("screen.state.ewma_turn", axis.Label(), EWMATurnWindowDays, math.Abs(diff), before, cur.Value)
	return Turn{Axis: string(axis), At: cur.At, Kind: "ewma", Text: text}, true
}

// link attaches the events within ±LinkDays of the turn.
func link(t Turn, events []Event) Turn {
	t.Linked = within(events, t.At.AddDate(0, 0, -LinkDays), t.At.AddDate(0, 0, LinkDays))
	return t
}

// within keeps events overlapping [from, to].
func within(events []Event, from, to time.Time) []Event {
	out := []Event{}
	for _, ev := range events {
		end := ev.To
		if end.IsZero() {
			end = ev.From
		}
		if !dayOf(end).Before(dayOf(from)) && !dayOf(ev.From).After(dayOf(to)) {
			out = append(out, ev)
		}
	}
	return out
}

// crop keeps the checks of [from, to]; the line is not extended to the edges.
func crop(seg Segment, from, to time.Time) Segment {
	out := Segment{Points: []Point{}, EWMA: []EPoint{}}
	for i, p := range seg.Points {
		if inRange(p.At, from, to) {
			out.Points = append(out.Points, p)
			out.EWMA = append(out.EWMA, seg.EWMA[i])
		}
	}
	return out
}

func arrow(d int) string {
	if d > 0 {
		return "↑"
	}
	return "↓"
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int { return int(dayOf(b).Sub(dayOf(a)).Hours() / 24) }

func inRange(t, from, to time.Time) bool {
	d := dayOf(t)
	return !d.Before(dayOf(from)) && !d.After(dayOf(to))
}
