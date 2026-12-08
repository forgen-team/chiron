package work

import (
	"context"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// [제안값] 흐름 병목 분리: review wait and incident time over the last
// 30 days above 20% of the member's focus time goes to the top of the
// allocation screen, before any person's range.
const (
	FlowWindowDays = 30
	FlowShareLimit = 0.20
)

// RecentLoss is focus time lost to interruptions in the flow window.
type RecentLoss struct {
	ReviewWaitHours float64 `json:"reviewWaitHours"`
	IncidentHours   float64 `json:"incidentHours"`
	OtherHours      float64 `json:"otherHours"`
	AvailableHours  float64 `json:"availableHours"`
	// Share is (review wait + incident) / available; Heavy when > FlowShareLimit.
	Share float64 `json:"share"`
	Heavy bool    `json:"heavy"`
}

// FlowWarning is one member over the flow limit.
type FlowWarning struct {
	MemberID string     `json:"memberId"`
	Name     string     `json:"name"`
	Loss     RecentLoss `json:"loss"`
	Text     string     `json:"text"`
}

type span struct{ from, to time.Time }

func spanOf(in store.Interruption) (span, error) {
	from, err := parseStored(in.StartsOn)
	if err != nil {
		return span{}, err
	}
	s := span{from: dayOf(from), to: dayOf(from)}
	if in.EndsOn != nil {
		to, err := parseStored(*in.EndsOn)
		if err != nil {
			return span{}, err
		}
		s.to = dayOf(to)
	}
	return s, nil
}

func (s span) covers(day time.Time) bool { return !day.Before(s.from) && !day.After(s.to) }

// recentLoss sums, per workday of the FlowWindowDays ending today, the hours
// each interruption takes (leave counts as a whole day and lowers what was
// available instead of counting as loss).
func recentLoss(m store.Member, rows []store.Interruption, today time.Time, week forecast.WorkWeek) RecentLoss {
	var out RecentLoss
	for d := FlowWindowDays - 1; d >= 0; d-- {
		day := today.AddDate(0, 0, -d)
		if !week.IsWorkday(day) {
			continue
		}
		out.AvailableHours += m.FocusHoursPerDay
		for _, in := range rows {
			s, err := spanOf(in)
			if err != nil || !s.covers(day) {
				continue
			}
			addLoss(&out, in, m.FocusHoursPerDay)
		}
	}
	if out.AvailableHours > 0 {
		out.Share = (out.ReviewWaitHours + out.IncidentHours) / out.AvailableHours
	}
	out.Heavy = out.Share > FlowShareLimit
	return out
}

func addLoss(out *RecentLoss, in store.Interruption, focus float64) {
	h := 0.0
	if in.Hours != nil {
		h = *in.Hours
	}
	switch in.Kind {
	case forecast.KindReviewWait:
		out.ReviewWaitHours += h
	case forecast.KindIncident:
		out.IncidentHours += h
	case forecast.KindLeave:
		out.AvailableHours -= focus
	default:
		out.OtherHours += h
	}
}

func flowText(l RecentLoss) string {
	parts := []string{}
	if l.ReviewWaitHours > 0 {
		parts = append(parts, kindLabel("review_wait")+" "+trimHours(l.ReviewWaitHours)+"h")
	}
	if l.IncidentHours > 0 {
		parts = append(parts, kindLabel("incident")+" "+trimHours(l.IncidentHours)+"h")
	}
	return i18n.T("screen.work.flow", FlowWindowDays, strings.Join(parts, " · "))
}

func (p *Planner) flowWarnings(d *memberData, cands []store.Member) []FlowWarning {
	out := []FlowWarning{}
	for _, m := range cands {
		l := recentLoss(m, d.interrupt[m.ID], p.today(), d.week)
		if l.Heavy {
			out = append(out, FlowWarning{MemberID: m.ID, Name: m.DisplayName, Loss: l, Text: flowText(l)})
		}
	}
	return out
}

// MaxAvailabilityDays [제안값]: four weeks ahead is enough to plan a sprint.
const MaxAvailabilityDays = 28

// DayCapacity is one day's focus time after planned interruptions.
type DayCapacity struct {
	Date    string  `json:"date"`
	Hours   float64 `json:"hours"`
	Workday bool    `json:"workday"`
	// Holiday is the 공휴일 name when the day is one (may be ""), else nil.
	Holiday *string `json:"holiday"`
}

// MemberAvailability is the 가용 시간 tab for one member.
type MemberAvailability struct {
	MemberID         string               `json:"memberId"`
	Name             string               `json:"name"`
	FocusHoursPerDay float64              `json:"focusHoursPerDay"`
	Days             []DayCapacity        `json:"days"`
	Interruptions    []store.Interruption `json:"interruptions"`
	Recent           RecentLoss           `json:"recent"`
}

// Availability lists active members (name order) from `from` for `days` days.
func (p *Planner) Availability(ctx context.Context, from time.Time, days int) ([]MemberAvailability, error) {
	if days <= 0 || days > MaxAvailabilityDays {
		return nil, invalidInput("work.bad_days", i18n.P("max", MaxAvailabilityDays))
	}
	d, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	from = dayOf(from)
	out := []MemberAvailability{}
	for _, m := range d.order {
		if m.ArchivedAt != nil {
			continue
		}
		a, err := availabilityOf(d, m, from, days, p.today())
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func availabilityOf(d *memberData, m store.Member, from time.Time, days int, today time.Time) (MemberAvailability, error) {
	rows := d.interrupt[m.ID]
	cal, err := d.calendar(m, from, today)
	if err != nil {
		return MemberAvailability{}, err
	}
	caps, err := cal.DailyCapacity(days)
	if err != nil {
		return MemberAvailability{}, err
	}
	a := MemberAvailability{MemberID: m.ID, Name: m.DisplayName, FocusHoursPerDay: m.FocusHoursPerDay,
		Interruptions: []store.Interruption{}, Recent: recentLoss(m, rows, today, d.week)}
	for i, h := range caps {
		day := from.AddDate(0, 0, i)
		date := day.Format(DayLayout)
		dc := DayCapacity{Date: date, Hours: h, Workday: cal.IsWorkday(day)}
		if name, ok := d.holidays[date]; ok {
			dc.Holiday = &name
		}
		a.Days = append(a.Days, dc)
	}
	lookback := today.AddDate(0, 0, -(FlowWindowDays - 1))
	for _, in := range rows {
		if s, err := spanOf(in); err == nil && !s.to.Before(lookback) {
			a.Interruptions = append(a.Interruptions, in)
		}
	}
	return a, nil
}
