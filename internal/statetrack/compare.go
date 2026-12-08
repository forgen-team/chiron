package statetrack

import (
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// [제안값] / (가): 전 14일 / 뒤 14일 / 뒤 15~28일.
const (
	DefaultBeforeDays = 14
	DefaultAfterDays  = 14
	DefaultLaterDays  = 28 // the third window ends this many days after the start
	MinSideBySide     = 2  // 양쪽 구간에 체크가 각각 2건 이상
	MaxWindowDays     = 90 // [제안값] upper bound when the user changes the windows
)

// Windows are the three comparison periods relative to the start day. After
// is [start, start+After−1]; Later is [start+After, start+Later−1].
type Windows struct {
	Before int `json:"before"`
	After  int `json:"after"`
	Later  int `json:"later"`
}

// DefaultWindows is O19 (가).
func DefaultWindows() Windows {
	return Windows{Before: DefaultBeforeDays, After: DefaultAfterDays, Later: DefaultLaterDays}
}

// Validate checks the user's windows.
func (w Windows) Validate() error {
	if w.Before < 1 || w.After < 1 || w.Later <= w.After || w.Before > MaxWindowDays || w.Later > MaxWindowDays {
		return i18n.E("intervention.bad_windows", i18n.P("max", MaxWindowDays))
	}
	return nil
}

// Period is one window's dates (inclusive).
type Period struct {
	Label string    `json:"label"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
}

// Cell is one axis in one window: the check values as a list, in date order
// — never an average or a difference.
type Cell struct {
	Values  []int `json:"values"`
	Unknown int   `json:"unknown"`
	Count   int   `json:"count"`
}

// AxisRow is one axis shown side by side.
type AxisRow struct {
	Axis  string `json:"axis"`
	Label string `json:"label"`
	Cells []Cell `json:"cells"`
}

// Comparison is the intervention detail content.
type Comparison struct {
	Windows     Windows   `json:"windows"`
	Periods     []Period  `json:"periods"`
	Rows        []AxisRow `json:"rows"`
	ShortAxes   []string  `json:"shortAxes"`
	ShortText   string    `json:"shortText"`
	OtherEvents []Event   `json:"otherEvents"`
	Notice      string    `json:"notice"`
}

// Compare lays the checks around one intervention side by side. selfID is
// the intervention itself, left out of "같은 기간 다른 일".
func Compare(checks []signals.StateCheck, events []Event, start time.Time, selfID string, w Windows) Comparison {
	start = dayOf(start)
	periods := []Period{
		{Label: i18n.T(i18n.Plural(w.Before, "screen.state.before_day", "screen.state.before_days"), w.Before), From: start.AddDate(0, 0, -w.Before), To: start.AddDate(0, 0, -1)},
		{Label: i18n.T(i18n.Plural(w.After, "screen.state.after_day", "screen.state.after_days"), w.After), From: start, To: start.AddDate(0, 0, w.After-1)},
		{Label: i18n.T("screen.state.later", w.After+1, w.Later), From: start.AddDate(0, 0, w.After), To: start.AddDate(0, 0, w.Later-1)},
	}
	out := Comparison{Windows: w, Periods: periods, Rows: []AxisRow{}, ShortAxes: []string{}, Notice: CompareNotice()}
	eff := signals.Effective(checks)
	for _, axis := range signals.StateAxes {
		row := AxisRow{Axis: string(axis), Label: axis.Label()}
		for _, p := range periods {
			row.Cells = append(row.Cells, cellOf(eff, axis, p))
		}
		if row.Cells[0].Count >= MinSideBySide && row.Cells[1].Count >= MinSideBySide {
			out.Rows = append(out.Rows, row)
		} else {
			out.ShortAxes = append(out.ShortAxes, axis.Label())
		}
	}
	if len(out.ShortAxes) > 0 {
		out.ShortText = i18n.T(ShortTextKey)
	}
	out.OtherEvents = others(within(events, periods[0].From, periods[2].To), selfID)
	return out
}

func cellOf(eff []signals.StateCheck, axis signals.StateAxis, p Period) Cell {
	c := Cell{Values: []int{}}
	for _, ch := range eff {
		if ch.Axis != axis || !inRange(ch.ObservedAt, p.From, p.To) {
			continue
		}
		c.Count++
		if ch.Known() {
			c.Values = append(c.Values, int(ch.Level))
		} else {
			c.Unknown++
		}
	}
	return c
}

func others(events []Event, selfID string) []Event {
	out := []Event{}
	for _, ev := range events {
		if ev.Kind == "intervention" && ev.ID == selfID {
			continue
		}
		out = append(out, ev)
	}
	return out
}
