package statetrack

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

var now = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

func ago(n int) time.Time { return now.AddDate(0, 0, -n) }

var seq int

// check builds a confirmed check; level 0 = '모름'.
func check(t *testing.T, axis signals.StateAxis, daysAgo, level int, mod ...func(*signals.StateCheckRecord)) signals.StateCheck {
	t.Helper()
	seq++
	r := signals.StateCheckRecord{ID: fmt.Sprintf("c%02d", seq), MemberID: "m", Axis: axis, ObservedAt: ago(daysAgo),
		Level: signals.Level(level), BasisNote: "근거", BasisMode: signals.ModeDid, CreatedAt: ago(daysAgo)}
	for _, f := range mod {
		f(&r)
	}
	c, err := signals.NewStateCheck(r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func series(tl Timeline, axis signals.StateAxis) Series {
	for _, s := range tl.Series {
		if s.Axis == string(axis) {
			return s
		}
	}
	return Series{}
}

func TestTimelineBreaksLongGapsWithoutInterpolation(t *testing.T) {
	cs := []signals.StateCheck{
		check(t, signals.AxisStress, 80, 3),
		check(t, signals.AxisStress, 70, 3),
		check(t, signals.AxisStress, 20, 4), // 50 days later → new segment
		check(t, signals.AxisStress, 10, 0), // '모름': a mark, never a value
	}
	s := series(Build(cs, nil, now, 84), signals.AxisStress)
	if len(s.Segments) != 2 || len(s.Segments[0].Points) != 2 || len(s.Segments[1].Points) != 1 {
		t.Fatalf("segments %+v, want [2 points] [1 point]", s.Segments)
	}
	if !s.TrendLine || len(s.Unknown) != 1 {
		t.Fatalf("trendLine %v unknown %d", s.TrendLine, len(s.Unknown))
	}
	// No point was invented between 70 and 20 days ago.
	total := 0
	for _, seg := range s.Segments {
		total += len(seg.Points)
		if len(seg.EWMA) != len(seg.Points) {
			t.Fatalf("EWMA points must sit on checks only: %+v", seg)
		}
	}
	if total != 3 {
		t.Fatalf("points %d, want 3 known checks only", total)
	}
}

func TestTimelineNeedsTwoChecksForTrend(t *testing.T) {
	s := series(Build([]signals.StateCheck{check(t, signals.AxisEnergy, 3, 2)}, nil, now, 28), signals.AxisEnergy)
	if s.TrendLine {
		t.Fatal("one check must not draw a trend line")
	}
}

func TestTimelineUsesOnlyEffectiveChecks(t *testing.T) {
	orig := check(t, signals.AxisEnergy, 10, 1)
	fixed := check(t, signals.AxisEnergy, 10, 3, func(r *signals.StateCheckRecord) {
		r.SupersedesID, r.OverrideReason, r.CreatedAt = orig.ID, "그날만 늦게 옴", ago(9)
	})
	gone := check(t, signals.AxisEnergy, 5, 1, func(r *signals.StateCheckRecord) { r.Excluded = true })
	s := series(Build([]signals.StateCheck{orig, fixed, gone}, nil, now, 28), signals.AxisEnergy)
	if len(s.Segments) != 1 || len(s.Segments[0].Points) != 1 || s.Segments[0].Points[0].CheckID != fixed.ID {
		t.Fatalf("want only the override, got %+v", s.Segments)
	}
}

func TestEWMAHalfLife(t *testing.T) {
	e := ewma([]Point{{At: ago(14), Level: 1}, {At: ago(0), Level: 5}})
	// 14 days = one half-life → α = 0.5 → 1 + 0.5·4 = 3.
	if e[1].Value != 3 {
		t.Fatalf("ewma %v, want 3", e[1].Value)
	}
}

func TestTurnsStepAndLinkedEvents(t *testing.T) {
	cs := []signals.StateCheck{check(t, signals.AxisStress, 12, 3), check(t, signals.AxisStress, 5, 5)}
	evs := []Event{
		{Kind: "interruption", ID: "i1", From: ago(9), To: ago(8), Text: "장애 대응 14h"},
		{Kind: "intervention", ID: "a1", From: ago(30), Text: "리뷰 당번 빼기"}, // 25 days before: not linked
	}
	tl := Build(cs, evs, now, 28)
	if len(tl.Turns) != 1 || tl.Turns[0].Kind != "step" {
		t.Fatalf("turns %+v", tl.Turns)
	}
	if len(tl.Turns[0].Linked) != 1 || tl.Turns[0].Linked[0].ID != "i1" {
		t.Fatalf("linked %+v, want only the interruption within ±7 days", tl.Turns[0].Linked)
	}
}

func TestStepTurnNeedsShortGap(t *testing.T) {
	cs := []signals.StateCheck{check(t, signals.AxisStress, 27, 2), check(t, signals.AxisStress, 2, 5)} // 25 days apart
	for _, turn := range Build(cs, nil, now, 28).Turns {
		if turn.Kind == "step" {
			t.Fatalf("checks 25 days apart are not a step turn: %+v", turn)
		}
	}
}

func TestCompareNeedsTwoChecksEachSide(t *testing.T) {
	start := ago(20)
	cs := []signals.StateCheck{
		check(t, signals.AxisStress, 30, 3), check(t, signals.AxisStress, 25, 5), // before
		check(t, signals.AxisStress, 18, 4), check(t, signals.AxisStress, 10, 3), // after 14
		check(t, signals.AxisEnergy, 30, 2), check(t, signals.AxisEnergy, 15, 3), // 1 + 1
	}
	evs := []Event{{Kind: "intervention", ID: "self", From: start}, {Kind: "intervention", ID: "other", From: ago(19), Text: "칭찬(공개)"}}
	c := Compare(cs, evs, start, "self", DefaultWindows())
	if len(c.Rows) != 1 || c.Rows[0].Axis != string(signals.AxisStress) {
		t.Fatalf("rows %+v, want stress only", c.Rows)
	}
	if got := c.Rows[0].Cells[0].Values; len(got) != 2 || got[0] != 3 || got[1] != 5 {
		t.Fatalf("before values %v, want [3 5] as a list", got)
	}
	if len(c.ShortAxes) != 3 || c.ShortText == "" {
		t.Fatalf("short axes %v", c.ShortAxes)
	}
	if len(c.OtherEvents) != 1 || c.OtherEvents[0].ID != "other" {
		t.Fatalf("other events %+v, want the other intervention only", c.OtherEvents)
	}
	if c.Periods[2].Label != "조치 뒤 15~28일" {
		t.Fatalf("third period %q", c.Periods[2].Label)
	}
}

func TestWindowsValidate(t *testing.T) {
	for _, w := range []Windows{{0, 14, 28}, {14, 14, 14}, {14, 14, 200}} {
		if w.Validate() == nil {
			t.Fatalf("%+v should be rejected", w)
		}
	}
	if DefaultWindows().Validate() != nil {
		t.Fatal("default windows rejected")
	}
}

// TestNoCausalWords: every sentence the server sends for the timeline and
// the intervention detail is free of effect / causal wording.
func TestNoCausalWords(t *testing.T) {
	for _, lang := range []string{i18n.KO, i18n.EN} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv(i18n.EnvLang, lang)
			noCausalWords(t)
		})
	}
	if len(FindForbidden("이 조치 덕분에 개선됐어요")) != 2 {
		t.Fatal("detector must catch 덕분·개선")
	}
}

// noCausalWords checks the fixed sentences and the built output in i18n.Lang().
func noCausalWords(t *testing.T) {
	for _, key := range FixedTextKeys {
		if s := i18n.T(key); s == key || FindForbidden(s) != nil {
			t.Fatalf("fixed text %s = %q has %v", key, s, FindForbidden(s))
		}
	}
	cs := []signals.StateCheck{
		check(t, signals.AxisStress, 40, 1), check(t, signals.AxisStress, 30, 5), check(t, signals.AxisStress, 25, 1),
		check(t, signals.AxisStress, 18, 5), check(t, signals.AxisStress, 10, 1), check(t, signals.AxisStress, 4, 5),
		check(t, signals.AxisEnergy, 20, 1), check(t, signals.AxisEnergy, 6, 5),
	}
	evs := []Event{{Kind: "intervention", ID: "a", From: ago(20), Text: "리뷰 당번 빼기"}}
	for _, v := range []any{Build(cs, evs, now, 84), Compare(cs, evs, ago(20), "a", DefaultWindows())} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if hits := FindForbidden(string(raw)); len(hits) > 0 {
			t.Fatalf("output has %v: %s", hits, raw)
		}
	}
}

// The English pair of the detector: whole words, any case, both lists always.
func TestNoCausalWordsEnglish(t *testing.T) {
	for _, s := range []string{"Energy improved after the action", "The change was effective", "Thanks to the break, stress got better",
		"A successful intervention", "Stress worsened", "Average level", "이 조치 덕분에 Improved"} {
		if len(FindForbidden(s)) == 0 {
			t.Errorf("%q passed the detector", s)
		}
	}
	for _, s := range []string{"Checks line up in time only", `{"effectiveFrom":"2026-11-01"}`, "Stopped because of a holiday",
		"Both checks are shown side by side"} {
		if hits := FindForbidden(s); len(hits) > 0 {
			t.Errorf("%q flagged %v", s, hits)
		}
	}
}
