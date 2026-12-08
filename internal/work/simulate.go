package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// TaskInfo is the work being allocated.
type TaskInfo struct {
	WorkItemID    *string `json:"workItemId"`
	Title         string  `json:"title"`
	TypeKey       string  `json:"typeKey"`
	TypeLabel     string  `json:"typeLabel"`
	EstimateHours float64 `json:"estimateHours"`
	EstimateBy    string  `json:"estimateBy"`
	// StartOn is the day this task may start, only when it is later than Start.
	StartOn string `json:"startOn,omitempty"`
}

// Plan is the allocation screen's content. Rows are in name order.
type Plan struct {
	Seed         uint64        `json:"seed"`
	Runs         int           `json:"runs"`
	Start        string        `json:"start"`
	Task         TaskInfo      `json:"task"`
	FlowWarnings []FlowWarning `json:"flowWarnings"`
	Rows         []Row         `json:"rows"`
	NeedsCheck   []NeedsCheck  `json:"needsCheck"`
	Notice       string        `json:"notice"`
}

// NeedsCheck is finished work the fit left out ("확인 필요").
type NeedsCheck struct {
	WorkItemID string `json:"workItemId"`
	Title      string `json:"title"`
	Reason     string `json:"reason"`
}

// simRun keeps what Fix needs besides the screen content.
type simRun struct {
	plan   Plan
	result forecast.Result
	queues map[string][]string
	task   TaskInfo
}

// Simulate runs one allocation and returns the screen content.
func (p *Planner) Simulate(ctx context.Context, req Request) (Plan, error) {
	run, err := p.run(ctx, req)
	if err != nil {
		return Plan{}, err
	}
	return run.plan, nil
}

func (p *Planner) run(ctx context.Context, req Request) (*simRun, error) {
	d, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	task, skipID, err := resolveTask(d, req)
	if err != nil {
		return nil, err
	}
	cands, err := resolveCandidates(d, req.Candidates)
	if err != nil {
		return nil, err
	}
	model, err := p.fit(d)
	if err != nil {
		return nil, err
	}
	today := p.today()
	start := today
	if !req.Start.IsZero() {
		start = dayOf(req.Start)
	}
	task.StartOn = formatNotBefore(notBefore(req.StartOn, start))
	run := &simRun{task: task, queues: map[string][]string{}}
	plans, err := p.plans(d, cands, task, skipID, start, req.StartOn, req.StateOff, run.queues)
	if err != nil {
		return nil, err
	}
	seed := pickSeed(req.Seed)
	if run.result, err = model.Simulate(plans, forecast.SimOptions{Seed: seed}); err != nil {
		return nil, simulateError(err)
	}
	run.plan = p.screen(d, model, cands, run.result, task, start)
	return run, nil
}

// formatNotBefore is the screen/stored form of a task start ("" = none).
func formatNotBefore(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(DayLayout)
}

func simulateError(err error) error {
	if errors.Is(err, forecast.ErrNoCapacity) {
		return invalidInput("work.no_focus_time")
	}
	if errors.Is(err, forecast.ErrInvalidInput) {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return err
}

func (p *Planner) plans(d *memberData, cands []store.Member, task TaskInfo, skipID string, start, startOn time.Time, off []string, queues map[string][]string) ([]forecast.MemberPlan, error) {
	today := p.today()
	out := make([]forecast.MemberPlan, 0, len(cands))
	for _, m := range cands {
		cal, err := d.calendar(m, start, today)
		if err != nil {
			return nil, err
		}
		var tasks []forecast.Task
		for _, w := range d.queue(m.ID, skipID) {
			tasks = append(tasks, forecast.Task{ID: w.ID, TypeKey: w.TypeKey, EstimateHours: w.EstimateHours})
			queues[m.ID] = append(queues[m.ID], w.ID)
		}
		tasks = append(tasks, forecast.Task{ID: "candidate", TypeKey: task.TypeKey, EstimateHours: task.EstimateHours, NotBefore: notBefore(startOn, start)})
		out = append(out, forecast.MemberPlan{MemberID: m.ID, Calendar: cal, Tasks: tasks, State: d.state.link(m.ID, off)})
	}
	return out, nil
}

func resolveTask(d *memberData, req Request) (TaskInfo, string, error) {
	if req.WorkItemID != "" {
		w, ok := d.item(req.WorkItemID)
		if !ok {
			return TaskInfo{}, "", d.itemMissing(req.WorkItemID, i18n.M("work.item_not_found"))
		}
		if w.Status != store.WorkPlanned {
			return TaskInfo{}, "", invalidInput("work.simulate_planned_only")
		}
		id := w.ID
		return TaskInfo{WorkItemID: &id, Title: w.Title, TypeKey: w.TypeKey, TypeLabel: d.types[w.TypeKey].Label,
			EstimateHours: w.EstimateHours, EstimateBy: w.EstimateBy}, w.ID, nil
	}
	t, ok := d.types[req.TypeKey]
	if !ok || t.Archived {
		return TaskInfo{}, "", invalidInput("work.type_required")
	}
	if !(req.EstimateHours > 0) {
		return TaskInfo{}, "", invalidInput("work.estimate_positive")
	}
	return TaskInfo{Title: req.Title, TypeKey: t.Key, TypeLabel: t.Label, EstimateHours: req.EstimateHours, EstimateBy: "me"}, "", nil
}

// resolveCandidates returns the chosen members in name order, whatever
// order the request listed them in (no ordering by any measure).
func resolveCandidates(d *memberData, ids []string) ([]store.Member, error) {
	if len(ids) == 0 {
		return nil, invalidInput("work.candidates_required")
	}
	if len(ids) > MaxCandidates {
		return nil, invalidInput("work.too_many_candidates", i18n.P("max", MaxCandidates))
	}
	want := map[string]bool{}
	for _, id := range ids {
		if o, ok := d.others[id]; ok {
			return nil, devOnly(o.DisplayName)
		}
		m, ok := d.members[id]
		switch {
		case !ok:
			return nil, invalidInput("member.not_found")
		case m.ArchivedAt != nil:
			return nil, invalidInput("work.archived_candidate", i18n.P("name", m.DisplayName))
		}
		want[id] = true
	}
	out := []store.Member{}
	for _, m := range d.order {
		if want[m.ID] {
			out = append(out, m)
		}
	}
	return out, nil
}

// fixedDetail is forecasts.model_detail: the engine snapshot plus what is
// needed to rerun the same simulation.
type fixedDetail struct {
	forecast.ModelDetail
	Source     string   `json:"source"` // fixed | started
	Start      string   `json:"start"`
	StartOn    string   `json:"start_on,omitempty"`
	Candidates []string `json:"candidates"`
	Queue      []string `json:"queue"`
	Estimate   float64  `json:"estimate_hours"`
}

func forecastRow(memberID string, tf forecast.TaskForecast, d any) (store.Forecast, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return store.Forecast{}, fmt.Errorf("model detail: %w", err)
	}
	return store.Forecast{
		MemberID: memberID,
		P05Hours: tf.Hours.P05, P25Hours: tf.Hours.P25, P50Hours: tf.Hours.P50, P75Hours: tf.Hours.P75, P95Hours: tf.Hours.P95,
		P50Date: tf.P50Date.UTC().Format(store.TimeLayout), P90Date: tf.P90Date.UTC().Format(store.TimeLayout),
		ModelDetail: string(raw),
	}, nil
}
