package work

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// DayLayout is how dates travel in this package's API ("2026-12-01").
const DayLayout = "2006-01-02"

// parseStored reads a stored timestamp (or a bare date) as UTC.
func parseStored(s string) (time.Time, error) {
	for _, layout := range []string{store.TimeLayout, DayLayout, time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("bad stored time %q", s)
}

// dayOf is the calendar date of t in its own zone, as UTC midnight. Dates in
// this app are UTC midnights (handlers store "2026-12-01" that way), so
// weekday checks and day arithmetic stay zone free.
func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// observations turns done work into forecast input (x_i).
func observations(items []store.WorkItem) ([]forecast.Observation, error) {
	out := make([]forecast.Observation, 0, len(items))
	for _, w := range items {
		if w.Status != store.WorkDone || w.ActualHours == nil || w.FinishedAt == nil {
			continue
		}
		fin, err := parseStored(*w.FinishedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, forecast.Observation{
			ID: w.ID, MemberID: w.MemberID, TypeKey: w.TypeKey,
			EstimateHours: w.EstimateHours, ActualHours: *w.ActualHours, FinishedAt: fin,
		})
	}
	return out, nil
}

func toForecastInterruption(in store.Interruption) (forecast.Interruption, error) {
	start, err := parseStored(in.StartsOn)
	if err != nil {
		return forecast.Interruption{}, err
	}
	out := forecast.Interruption{Kind: in.Kind, StartsOn: start, Planned: in.Planned}
	if in.EndsOn != nil {
		if out.EndsOn, err = parseStored(*in.EndsOn); err != nil {
			return forecast.Interruption{}, err
		}
	}
	if in.Hours != nil {
		out.Hours = *in.Hours
	}
	return out, nil
}

// splitInterruptions converts rows and separates planned from unplanned.
func splitInterruptions(rows []store.Interruption) (planned, unplanned []forecast.Interruption, err error) {
	for _, row := range rows {
		in, err := toForecastInterruption(row)
		if err != nil {
			return nil, nil, err
		}
		if in.Planned {
			planned = append(planned, in)
		} else {
			unplanned = append(unplanned, in)
		}
	}
	return planned, unplanned, nil
}

// calendar is one member's calendar from start: weekends and the
// user's holidays have no focus time. Unplanned loss is resampled from the
// DefaultUnplannedDays before today.
func (d *memberData) calendar(m store.Member, start, today time.Time) (forecast.Calendar, error) {
	planned, unplanned, err := splitInterruptions(d.interrupt[m.ID])
	if err != nil {
		return forecast.Calendar{}, err
	}
	week := d.week
	ratios, err := forecast.UnplannedRatios(unplanned, m.FocusHoursPerDay, today, forecast.DefaultUnplannedDays, week)
	if err != nil {
		return forecast.Calendar{}, err
	}
	return forecast.Calendar{
		Start: start, FocusHoursPerDay: m.FocusHoursPerDay, WorkWeek: week,
		Planned: planned, UnplannedRatios: ratios,
	}, nil
}

// memberData is what the planner loads once per request. Only dev members
// and their work are in it (배분·속도는 개발 직군만, 직군); the others
// are kept apart so requests naming them get a clear 400.
type memberData struct {
	members   map[string]store.Member
	order     []store.Member // by name (store order)
	items     []store.WorkItem
	others    map[string]store.Member // not dev (미정 included): never allocated
	otherWork map[string]bool         // ids of their work items
	interrupt map[string][]store.Interruption
	reviews   []store.EstimateReview
	types     map[string]store.WorkType
	state     *stateView // state link (nil = off)
	week      forecast.WorkWeek
	holidays  map[string]string // date → name
}

func (p *Planner) load(ctx context.Context) (*memberData, error) {
	members, err := p.Store.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	d := &memberData{members: map[string]store.Member{}, others: map[string]store.Member{}, otherWork: map[string]bool{},
		interrupt: map[string][]store.Interruption{}, types: map[string]store.WorkType{}}
	d.splitMembers(members)
	items, err := p.Store.ListWorkItems(ctx, store.WorkItemFilter{})
	if err != nil {
		return nil, err
	}
	d.splitItems(items)
	ins, err := p.Store.ListInterruptions(ctx, "", "")
	if err != nil {
		return nil, err
	}
	for _, in := range ins {
		d.interrupt[in.MemberID] = append(d.interrupt[in.MemberID], in)
	}
	if d.reviews, err = p.Store.ListEstimateReviews(ctx, ""); err != nil {
		return nil, err
	}
	types, err := p.Store.ListWorkTypes(ctx, true)
	if err != nil {
		return nil, err
	}
	for _, t := range types {
		d.types[t.Key] = t
	}
	if d.state, err = p.loadState(ctx); err != nil {
		return nil, err
	}
	if err := d.loadHolidays(ctx, p.Store); err != nil {
		return nil, err
	}
	return d, nil
}

// splitMembers keeps dev members (name order) apart from the rest.
func (d *memberData) splitMembers(members []store.Member) {
	for _, m := range members {
		if !m.Allocatable() {
			d.others[m.ID] = m
			continue
		}
		d.members[m.ID] = m
		d.order = append(d.order, m)
	}
}

// splitItems keeps dev members' work: only it feeds the fit (team pooling
// included), queues and checks. Other work stays recorded, out of every calculation.
func (d *memberData) splitItems(items []store.WorkItem) {
	for _, w := range items {
		if _, ok := d.members[w.MemberID]; ok {
			d.items = append(d.items, w)
		} else {
			d.otherWork[w.ID] = true
		}
	}
}

// queue is a member's work ahead of the candidate: in progress first, then
// planned, oldest first. [추정] An in-progress item counts with its whole
// estimate: progress is not recorded, so this errs toward later, wider dates.
func (d *memberData) queue(memberID string, skip ...string) []store.WorkItem {
	var started, planned []store.WorkItem
	for i := len(d.items) - 1; i >= 0; i-- { // items are newest first
		w := d.items[i]
		if w.MemberID != memberID || slices.Contains(skip, w.ID) {
			continue
		}
		switch w.Status {
		case store.WorkInProgress:
			started = append(started, w)
		case store.WorkPlanned:
			planned = append(planned, w)
		}
	}
	return append(started, planned...)
}

// devOnly is the 400 for a member or item outside allocation.
func devOnly(name string) error {
	return invalidInput("work.not_dev_member", i18n.L("rule", i18n.M(store.DevOnlyKey)), i18n.P("name", name))
}

// itemMissing explains why a work item id is not in the planner's data.
func (d *memberData) itemMissing(id string, notFound i18n.Msg) error {
	if d.otherWork[id] {
		return invalidInput("work.not_dev_member_task", i18n.L("rule", i18n.M(store.DevOnlyKey)))
	}
	return invalidInput(notFound.Key, notFound.Params...)
}

func (d *memberData) item(id string) (store.WorkItem, bool) {
	for _, w := range d.items {
		if w.ID == id {
			return w, true
		}
	}
	return store.WorkItem{}, false
}

// loadHolidays turns the 공휴일 setting into the work week every calendar
// uses ("주말·공휴일(설정) 0").
func (d *memberData) loadHolidays(ctx context.Context, st Store) error {
	hs, err := st.Holidays(ctx)
	if err != nil {
		return err
	}
	d.holidays = map[string]string{}
	for _, h := range hs {
		day, err := time.Parse(DayLayout, h.Date)
		if err != nil {
			return fmt.Errorf("holiday %q: %w", h.Date, err)
		}
		d.week.Holidays = append(d.week.Holidays, day)
		d.holidays[h.Date] = h.Name
	}
	return nil
}
