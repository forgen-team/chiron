package work

import (
	"context"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// 여러 일을 묶은 배분안("배분안 A 90% 12/12 · 배분안 B 90% 12/9").
// Each option says who takes each task; every option runs with the same seed
// and the team date is, per run, the latest member's finish. Options are shown
// side by side in the order the user made them — no rank, score or pick.

// [제안값] 묶음 크기: a sprint's handful of tasks, A/B and at most a C.
const (
	MaxBundleTasks   = 10
	MaxBundleOptions = 3
)

// OptionLabels name options by position.
var OptionLabels = []string{"A", "B", "C"}

// BundleTask is one new task in the bundle.
// WorkItemID picks an already recorded planned item: its title, type and
// estimate come from the record, and fixing moves it instead of creating one.
type BundleTask struct {
	WorkItemID    string  `json:"workItemId,omitempty"`
	Title         string  `json:"title"`
	TypeKey       string  `json:"typeKey"`
	EstimateHours float64 `json:"estimateHours"`
	// StartOn ("2026-12-01") is the first day this task may be worked on;
	// empty = the bundle's Start. Earlier than Start changes nothing.
	StartOn string `json:"startOn,omitempty"`
}

// BundleRequest is a set of tasks and the options to compare. Options[o][i]
// is the member who takes task i in option o.
type BundleRequest struct {
	Tasks    []BundleTask
	Options  [][]string
	Start    time.Time // date; zero = today
	Seed     *uint64   // nil = pick one
	StateOff []string
}

// BundleTaskInfo is a task as the screen shows it.
type BundleTaskInfo struct {
	Index int `json:"index"`
	BundleTask
	TypeLabel string `json:"typeLabel"`
}

// BundleRowTask is one task's finish range within its member's queue.
type BundleRowTask struct {
	Index   int     `json:"index"`
	Title   string  `json:"title"`
	P50Date string  `json:"p50Date"`
	P90Date string  `json:"p90Date"`
	History History `json:"history"`
}

// BundleRow is one member in one option: dates and reasons only.
type BundleRow struct {
	MemberID  string          `json:"memberId"`
	Name      string          `json:"name"`
	P50Date   string          `json:"p50Date"`
	P90Date   string          `json:"p90Date"`
	Tasks     []BundleRowTask `json:"tasks"`
	Reasons   []string        `json:"reasons"`
	StateLink string          `json:"stateLink"`
	State     *StateNote      `json:"state"`
}

// BundleOption is one 배분안: the team date and the members in name order.
type BundleOption struct {
	Label       string      `json:"label"`
	TeamP50Date string      `json:"teamP50Date"`
	TeamP90Date string      `json:"teamP90Date"`
	Rows        []BundleRow `json:"rows"`
}

// BundlePlan is the 배분안 비교 screen's content.
type BundlePlan struct {
	Seed         uint64           `json:"seed"`
	Runs         int              `json:"runs"`
	Start        string           `json:"start"`
	Tasks        []BundleTaskInfo `json:"tasks"`
	Options      []BundleOption   `json:"options"`
	FlowWarnings []FlowWarning    `json:"flowWarnings"`
	NeedsCheck   []NeedsCheck     `json:"needsCheck"`
	Notice       string           `json:"notice"`
}

// bundleRun keeps what FixBundle needs besides the screen content.
type bundleRun struct {
	plan    BundlePlan
	results []forecast.Result
	members [][]store.Member      // [option] assignees in name order
	queues  []map[string][]string // [option] member → queue ids before the bundle
}

// SimulateBundle runs every option and returns them side by side.
func (p *Planner) SimulateBundle(ctx context.Context, req BundleRequest) (BundlePlan, error) {
	run, err := p.runBundle(ctx, req)
	if err != nil {
		return BundlePlan{}, err
	}
	return run.plan, nil
}

func (p *Planner) runBundle(ctx context.Context, req BundleRequest) (*bundleRun, error) {
	d, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := resolveBundleTasks(d, req.Tasks)
	if err != nil {
		return nil, err
	}
	members, err := resolveOptions(d, req.Options, len(tasks))
	if err != nil {
		return nil, err
	}
	model, err := p.fit(d)
	if err != nil {
		return nil, err
	}
	start := p.today()
	if !req.Start.IsZero() {
		start = dayOf(req.Start)
	}
	seed := pickSeed(req.Seed)
	run := &bundleRun{members: members}
	for o, assign := range req.Options {
		plans, queues, err := p.bundlePlans(d, members[o], assign, tasks, start, req.StateOff)
		if err != nil {
			return nil, err
		}
		res, err := model.Simulate(plans, forecast.SimOptions{Seed: seed})
		if err != nil {
			return nil, simulateError(err)
		}
		run.results, run.queues = append(run.results, res), append(run.queues, queues)
	}
	run.plan = p.bundleScreen(d, run, tasks, start, seed)
	return run, nil
}

func resolveBundleTasks(d *memberData, in []BundleTask) ([]BundleTaskInfo, error) {
	if len(in) == 0 || len(in) > MaxBundleTasks {
		return nil, invalidInput("work.bundle_task_count", i18n.P("max", MaxBundleTasks))
	}
	out := make([]BundleTaskInfo, 0, len(in))
	seen := map[string]bool{}
	for i, t := range in {
		var info BundleTaskInfo
		var err error
		startOn, err := parseStartOn(i, t.StartOn)
		if err != nil {
			return nil, err
		}
		if t.WorkItemID != "" {
			if seen[t.WorkItemID] {
				return nil, invalidInput("work.bundle_duplicate")
			}
			seen[t.WorkItemID] = true
			info, err = recordedTask(d, i, t.WorkItemID)
		} else {
			info, err = newTask(d, i, t)
		}
		if err != nil {
			return nil, err
		}
		info.StartOn = startOn
		out = append(out, info)
	}
	return out, nil
}

// parseStartOn checks a task's start date and returns it in DayLayout ("" = none).
func parseStartOn(i int, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	t, err := time.Parse(DayLayout, s)
	if err != nil {
		return "", invalidInput("work.bundle_bad_start", i18n.P("n", i+1))
	}
	return t.Format(DayLayout), nil
}

// recordedTask is a planned item already on record (R1b): the record's
// title, type and estimate, whatever the request said.
func recordedTask(d *memberData, i int, id string) (BundleTaskInfo, error) {
	w, ok := d.item(id)
	if !ok {
		return BundleTaskInfo{}, d.itemMissing(id, i18n.M("work.bundle_task_not_found", i18n.P("n", i+1)))
	}
	if w.Status != store.WorkPlanned {
		return BundleTaskInfo{}, invalidInput("work.bundle_planned_only", i18n.P("title", w.Title))
	}
	t := BundleTask{WorkItemID: w.ID, Title: w.Title, TypeKey: w.TypeKey, EstimateHours: w.EstimateHours}
	return BundleTaskInfo{Index: i, BundleTask: t, TypeLabel: d.types[w.TypeKey].Label}, nil
}

func newTask(d *memberData, i int, t BundleTask) (BundleTaskInfo, error) {
	wt, ok := d.types[t.TypeKey]
	if !ok || wt.Archived {
		return BundleTaskInfo{}, invalidInput("work.bundle_type_required", i18n.P("n", i+1))
	}
	if t.Title == "" || !(t.EstimateHours > 0) {
		return BundleTaskInfo{}, invalidInput("work.bundle_fields_required", i18n.P("n", i+1))
	}
	return BundleTaskInfo{Index: i, BundleTask: t, TypeLabel: wt.Label}, nil
}

// existingIDs are the recorded items in the bundle: they leave their
// current owner's queue, since the options decide who takes them.
func existingIDs(tasks []BundleTaskInfo) []string {
	var out []string
	for _, t := range tasks {
		if t.WorkItemID != "" {
			out = append(out, t.WorkItemID)
		}
	}
	return out
}

// resolveOptions checks every assignment and returns each option's
// assignees in name order (never ordered by any measure).
func resolveOptions(d *memberData, options [][]string, nTasks int) ([][]store.Member, error) {
	if len(options) == 0 || len(options) > MaxBundleOptions {
		return nil, invalidInput("work.bundle_option_count", i18n.P("max", MaxBundleOptions))
	}
	out := make([][]store.Member, 0, len(options))
	for o, assign := range options {
		if len(assign) != nTasks {
			return nil, invalidInput("work.bundle_assignee_required", i18n.P("option", OptionLabels[o]))
		}
		ids := map[string]bool{}
		for _, id := range assign {
			ids[id] = true
		}
		uniq := make([]string, 0, len(ids))
		for id := range ids {
			uniq = append(uniq, id)
		}
		ms, err := resolveCandidates(d, uniq)
		if err != nil {
			return nil, err
		}
		out = append(out, ms)
	}
	return out, nil
}

// bundleTaskID marks a bundle task inside a member's forecast queue.
func bundleTaskID(i int) string { return fmt.Sprintf("bundle-%d", i) }

// bundlePlans queues, per member, their existing work first and then the
// bundle tasks given to them in task order.
func (p *Planner) bundlePlans(d *memberData, members []store.Member, assign []string, tasks []BundleTaskInfo, start time.Time, off []string) ([]forecast.MemberPlan, map[string][]string, error) {
	today := p.today()
	queues := map[string][]string{}
	out := make([]forecast.MemberPlan, 0, len(members))
	for _, m := range members {
		cal, err := d.calendar(m, start, today)
		if err != nil {
			return nil, nil, err
		}
		var fts []forecast.Task
		for _, w := range d.queue(m.ID, existingIDs(tasks)...) {
			fts = append(fts, forecast.Task{ID: w.ID, TypeKey: w.TypeKey, EstimateHours: w.EstimateHours})
			queues[m.ID] = append(queues[m.ID], w.ID)
		}
		for i, t := range tasks {
			if assign[i] == m.ID {
				fts = append(fts, forecast.Task{ID: bundleTaskID(i), TypeKey: t.TypeKey, EstimateHours: t.EstimateHours, NotBefore: bundleNotBefore(t, start)})
			}
		}
		out = append(out, forecast.MemberPlan{MemberID: m.ID, Calendar: cal, Tasks: fts, State: d.state.link(m.ID, off)})
	}
	return out, queues, nil
}

// bundleNotBefore is the task's own start when it is later than the bundle's.
func bundleNotBefore(t BundleTaskInfo, start time.Time) time.Time {
	if t.StartOn == "" {
		return time.Time{}
	}
	on, err := time.Parse(DayLayout, t.StartOn) // checked in resolveBundleTasks
	if err != nil {
		return time.Time{}
	}
	return notBefore(on, start)
}
