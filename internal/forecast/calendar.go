package forecast

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"
)

// Interruption kinds (work_interruptions.kind).
const (
	KindIncident   = "incident"
	KindReviewWait = "review_wait"
	KindLeave      = "leave"
	KindOncall     = "oncall"
	KindOther      = "other"
)

// Interruption is one work_interruptions row. Leave takes the whole day;
// other kinds take Hours per day from StartsOn to EndsOn (zero = one day).
type Interruption struct {
	Kind     string
	StartsOn time.Time
	EndsOn   time.Time
	Hours    float64
	Planned  bool
}

func (in Interruption) covers(day time.Time) bool {
	start := dateOf(in.StartsOn)
	end := start
	if !in.EndsOn.IsZero() {
		end = dateOf(in.EndsOn)
	}
	return !day.Before(start) && !day.After(end)
}

// hoursOn is the focus time this interruption takes on a covered day.
func (in Interruption) hoursOn(focus float64) float64 {
	if in.Kind == KindLeave {
		return focus
	}
	return math.Max(0, in.Hours)
}

// WorkWeek says which days have focus time at all.
type WorkWeek struct {
	// NonWorking defaults to Saturday and Sunday when nil.
	NonWorking []time.Weekday
	Holidays   []time.Time
}

// IsWorkday reports whether day can hold focus time.
func (w WorkWeek) IsWorkday(day time.Time) bool {
	off := w.NonWorking
	if off == nil {
		off = []time.Weekday{time.Saturday, time.Sunday}
	}
	for _, wd := range off {
		if day.Weekday() == wd {
			return false
		}
	}
	d := dateOf(day)
	for _, h := range w.Holidays {
		if dateOf(h).Equal(d) {
			return false
		}
	}
	return true
}

// Calendar is one member's availability from Start onward (c_d).
type Calendar struct {
	Start            time.Time
	FocusHoursPerDay float64 // members.focus_hours_per_day
	WorkWeek
	// Planned are scheduled interruptions (leave, on-call) subtracted up front.
	Planned []Interruption
	// UnplannedRatios are daily shares of focus time lost to unplanned
	// interruptions over the recent window, resampled one per workday. See
	// UnplannedRatios to build it from work_interruptions.
	UnplannedRatios []float64
}

func (c Calendar) validate() error {
	if !(c.FocusHoursPerDay > 0) {
		return fmt.Errorf("%w: focus hours per day must be > 0", ErrInvalidInput)
	}
	if c.Start.IsZero() {
		return fmt.Errorf("%w: calendar start is required", ErrInvalidInput)
	}
	for _, r := range c.UnplannedRatios {
		if r < 0 || r > 1 || math.IsNaN(r) {
			return fmt.Errorf("%w: unplanned ratio %v outside [0,1]", ErrInvalidInput, r)
		}
	}
	return nil
}

// baseCapacity is focus hours minus planned interruptions for each day of the
// horizon (before random unplanned loss).
func (c Calendar) baseCapacity() []float64 {
	base := make([]float64, MaxHorizonDays)
	start := dateOf(c.Start)
	for d := range base {
		day := start.AddDate(0, 0, d)
		if !c.IsWorkday(day) {
			continue
		}
		hours := c.FocusHoursPerDay
		for _, in := range c.Planned {
			if in.covers(day) {
				hours -= in.hoursOn(c.FocusHoursPerDay)
			}
		}
		base[d] = math.Max(0, hours)
	}
	return base
}

// dateOf truncates to midnight in t's own location.
func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// calWalk is one Monte Carlo run's position in a member's calendar.
type calWalk struct {
	base   []float64
	ratios []float64
	day    int
	left   float64
}

func newCalWalk(base, ratios []float64, r *rand.Rand) calWalk {
	w := calWalk{base: base, ratios: ratios}
	w.left = w.capacity(0, r)
	return w
}

func (w *calWalk) capacity(d int, r *rand.Rand) float64 {
	c := w.base[d]
	if c == 0 || len(w.ratios) == 0 {
		return c
	}
	return c * (1 - w.ratios[r.IntN(len(w.ratios))])
}

// waitUntil moves the walk forward to day d when it is still earlier: the time
// left on earlier days is not used, and the new day gets its own capacity
// draw. At or past d it does nothing (and draws nothing), so a walk without
// a later start keeps its random stream.
func (w *calWalk) waitUntil(d int, r *rand.Rand) error {
	if d <= w.day {
		return nil
	}
	if d >= len(w.base) {
		return ErrNoCapacity
	}
	w.day = d
	w.left = w.capacity(d, r)
	return nil
}

// consume spends h focus hours and returns the day index it finishes on.
func (w *calWalk) consume(h float64, r *rand.Rand) (int, error) {
	for h > w.left {
		h -= w.left
		w.day++
		if w.day >= len(w.base) {
			return 0, ErrNoCapacity
		}
		w.left = w.capacity(w.day, r)
	}
	w.left -= h
	return w.day, nil
}

// UnplannedRatios turns recent unplanned interruptions into per-workday loss
// shares over the windowDays before until ("최근 90일 … 일별로 재표본").
// Days without interruptions count as 0, so a quiet period lowers the mean.
func UnplannedRatios(ins []Interruption, focusHoursPerDay float64, until time.Time, windowDays int, week WorkWeek) ([]float64, error) {
	if !(focusHoursPerDay > 0) || windowDays <= 0 {
		return nil, fmt.Errorf("%w: focus hours and window must be > 0", ErrInvalidInput)
	}
	end := dateOf(until)
	var out []float64
	for d := windowDays; d >= 1; d-- {
		day := end.AddDate(0, 0, -d)
		if !week.IsWorkday(day) {
			continue
		}
		var lost float64
		for _, in := range ins {
			if !in.Planned && in.covers(day) {
				lost += in.hoursOn(focusHoursPerDay)
			}
		}
		out = append(out, math.Min(1, lost/focusHoursPerDay))
	}
	return out, nil
}
