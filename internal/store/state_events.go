package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/statetrack"
)

// stateRecords is everything the state screens and the state signal preview
// read for one member. Evidence is the approved table only.
type stateRecords struct {
	member        Member
	checks        []signals.StateCheck
	evidence      []Evidence
	interruptions []Interruption
	work          []WorkItem
	firstForecast map[string]Forecast // work item id → earliest fixed forecast
	interventions []Intervention
	meetings      []Meeting
	axisLabels    map[string]string
}

func (s *SQLiteStore) loadStateRecords(ctx context.Context, memberID string) (*stateRecords, error) {
	m, err := s.GetMember(ctx, memberID)
	if err != nil {
		return nil, err
	}
	r := &stateRecords{member: m, firstForecast: map[string]Forecast{}, axisLabels: map[string]string{}}
	rows, err := s.ListStateChecks(ctx, memberID)
	if err != nil {
		return nil, err
	}
	if r.checks, err = SignalChecks(rows); err != nil {
		return nil, err
	}
	if r.evidence, err = listEvidence(ctx, s.db, `WHERE e.member_id = ? AND e.excluded_at IS NULL`, memberID); err != nil {
		return nil, err
	}
	if err := s.loadWorkRecords(ctx, r); err != nil {
		return nil, err
	}
	if r.interventions, err = s.ListInterventions(ctx, memberID); err != nil {
		return nil, err
	}
	if r.meetings, err = s.ListMeetings(ctx, memberID); err != nil {
		return nil, err
	}
	axes, err := s.ListAxes(ctx)
	for _, a := range axes {
		r.axisLabels[a.Key] = a.Label
	}
	return r, err
}

func (s *SQLiteStore) loadWorkRecords(ctx context.Context, r *stateRecords) error {
	var err error
	if r.interruptions, err = s.ListInterruptions(ctx, r.member.ID, ""); err != nil {
		return err
	}
	if !r.member.Allocatable() {
		return nil // 배분·속도는 개발 직군만(직군): 다른 직군의 일 기록은 상태 계산에 쓰지 않는다
	}
	if r.work, err = s.ListWorkItems(ctx, WorkItemFilter{MemberID: r.member.ID}); err != nil {
		return err
	}
	fs, err := s.ListForecasts(ctx, "")
	if err != nil {
		return err
	}
	for _, f := range fs { // made_at order: the first one per item is the fixed one
		if f.WorkItemID != nil && f.MemberID == r.member.ID {
			if _, seen := r.firstForecast[*f.WorkItemID]; !seen {
				r.firstForecast[*f.WorkItemID] = f
			}
		}
	}
	return nil
}

// overP90 reports finished work whose actual hours passed the fixed 90%
// upper bound (p95_hours — the same bound signals uses).
func (r *stateRecords) overP90(w WorkItem) bool {
	f, ok := r.firstForecast[w.ID]
	return ok && w.Status == WorkDone && w.ActualHours != nil && w.FinishedAt != nil && *w.ActualHours > f.P95Hours
}

// stateEvidenceMode and interruptionText are message keys.
var stateEvidenceMode = map[string]string{"said": "screen.state_event.said", "did": "screen.state_event.did"}

var interruptionText = map[string]string{
	"incident": "screen.work.kind_incident", "review_wait": "screen.work.kind_review_wait", "leave": "screen.work.kind_leave",
	"oncall": "screen.work.kind_oncall", "other": "screen.work.kind_other",
}

// events are the linked items: approved evidence, interruptions, work
// past P90, interventions and meetings. They state only when they happened.
func (r *stateRecords) events(now time.Time) ([]statetrack.Event, error) {
	var out []statetrack.Event
	add := func(kind, id, from, to, text, axis string) error {
		ev := statetrack.Event{Kind: kind, ID: id, Text: text, AxisKey: axis}
		var err error
		if ev.From, err = parseStateTime(from); err != nil {
			return err
		}
		if to != "" {
			if ev.To, err = parseStateTime(to); err != nil {
				return err
			}
		}
		out = append(out, ev)
		return nil
	}
	if err := r.evidenceEvents(add); err != nil {
		return nil, err
	}
	if err := r.workEvents(add); err != nil {
		return nil, err
	}
	for _, iv := range r.interventions {
		end := deref(iv.EndedOn)
		if end == "" {
			end = formatTime(now)
		}
		if err := add("intervention", iv.ID, iv.StartedOn, end, i18n.T("screen.state_event.action", iv.Summary), ""); err != nil {
			return nil, err
		}
	}
	for _, m := range r.meetings {
		if m.HeldAt != nil && m.Status != MeetingPlanned {
			if err := add("meeting", m.ID, *m.HeldAt, "", i18n.T("screen.state_event.meeting"), ""); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

type addEvent func(kind, id, from, to, text, axis string) error

func (r *stateRecords) evidenceEvents(add addEvent) error {
	for _, e := range r.evidence {
		text := i18n.T("screen.state_event.evidence", i18n.T(stateEvidenceMode[e.Mode]), r.axisLabels[e.AxisKey], e.Quote)
		if err := add("evidence", e.ID, e.ObservedAt, "", text, e.AxisKey); err != nil {
			return err
		}
	}
	return nil
}

func (r *stateRecords) workEvents(add addEvent) error {
	for _, in := range r.interruptions {
		text := in.Kind
		if key, ok := interruptionText[in.Kind]; ok {
			text = i18n.T(key)
		}
		if in.Hours != nil {
			text += fmt.Sprintf(" %sh", strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", *in.Hours), "0"), "."))
		}
		if err := add("interruption", in.ID, in.StartsOn, deref(in.EndsOn), text, ""); err != nil {
			return err
		}
	}
	for _, w := range r.work {
		if r.overP90(w) {
			if err := add("work_over_p90", w.ID, *w.FinishedAt, "", i18n.T("screen.state_event.over_p90", w.Title), ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// StateTimeline is the timeline of the last `days` days.
func (s *SQLiteStore) StateTimeline(ctx context.Context, memberID string, days int) (statetrack.Timeline, error) {
	r, err := s.loadStateRecords(ctx, memberID)
	if err != nil {
		return statetrack.Timeline{}, err
	}
	now := s.now()
	evs, err := r.events(now)
	if err != nil {
		return statetrack.Timeline{}, err
	}
	return statetrack.Build(r.checks, evs, now, days), nil
}

// InterventionComparison is the side-by-side view of one intervention.
func (s *SQLiteStore) InterventionComparison(ctx context.Context, id string, w statetrack.Windows) (Intervention, statetrack.Comparison, error) {
	iv, err := s.GetIntervention(ctx, id)
	if err != nil {
		return Intervention{}, statetrack.Comparison{}, err
	}
	r, err := s.loadStateRecords(ctx, iv.MemberID)
	if err != nil {
		return Intervention{}, statetrack.Comparison{}, err
	}
	evs, err := r.events(s.now())
	if err != nil {
		return Intervention{}, statetrack.Comparison{}, err
	}
	start, err := parseStateTime(iv.StartedOn)
	if err != nil {
		return Intervention{}, statetrack.Comparison{}, err
	}
	return iv, statetrack.Compare(r.checks, evs, start, iv.ID, w), nil
}
