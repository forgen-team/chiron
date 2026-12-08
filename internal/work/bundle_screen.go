package work

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/store"
)

func (p *Planner) bundleScreen(d *memberData, run *bundleRun, tasks []BundleTaskInfo, start time.Time, seed uint64) BundlePlan {
	plan := BundlePlan{Seed: seed, Start: start.Format(DayLayout), Tasks: tasks, Options: []BundleOption{},
		FlowWarnings: p.flowWarnings(d, unionMembers(d, run.members)), NeedsCheck: []NeedsCheck{}, Notice: Notice()}
	for o, res := range run.results {
		plan.Runs = res.Runs
		opt := BundleOption{Label: OptionLabels[o], Rows: []BundleRow{},
			TeamP50Date: res.TeamP50Date.Format(DayLayout), TeamP90Date: res.TeamP90Date.Format(DayLayout)}
		for i, mf := range res.Members {
			opt.Rows = append(opt.Rows, bundleRow(d, run.members[o][i], mf, tasks, start))
		}
		plan.Options = append(plan.Options, opt)
	}
	return plan
}

func bundleRow(d *memberData, m store.Member, mf forecast.MemberForecast, tasks []BundleTaskInfo, start time.Time) BundleRow {
	row := BundleRow{MemberID: m.ID, Name: m.DisplayName, Tasks: []BundleRowTask{},
		P50Date: mf.P50Date.Format(DayLayout), P90Date: mf.P90Date.Format(DayLayout),
		Reasons: reasons(d, m, start, mf.P90Date, existingIDs(tasks)...)}
	last := mf.Tasks[len(mf.Tasks)-1]
	row.StateLink, row.State = string(last.Detail.StateLink), d.state.note(m.ID, last.Detail.StateLink)
	for _, tf := range mf.Tasks {
		i, ok := bundleIndex(tf.TaskID)
		if !ok {
			continue
		}
		row.Tasks = append(row.Tasks, BundleRowTask{Index: i, Title: tasks[i].Title,
			P50Date: tf.P50Date.Format(DayLayout), P90Date: tf.P90Date.Format(DayLayout), History: history(tf.Estimate)})
	}
	return row
}

func bundleIndex(taskID string) (int, bool) {
	var i int
	if !strings.HasPrefix(taskID, "bundle-") {
		return 0, false
	}
	_, err := fmt.Sscanf(taskID, "bundle-%d", &i)
	return i, err == nil
}

// unionMembers is everyone in any option, in name order.
func unionMembers(d *memberData, opts [][]store.Member) []store.Member {
	out := []store.Member{}
	for _, m := range d.order {
		if slices.ContainsFunc(opts, func(ms []store.Member) bool {
			return slices.ContainsFunc(ms, func(x store.Member) bool { return x.ID == m.ID })
		}) {
			out = append(out, m)
		}
	}
	return out
}

// FixedBundle is the outcome of "결과 고정" for one 배분안.
type FixedBundle struct {
	Plan      BundlePlan       `json:"plan"`
	Option    string           `json:"option"`
	WorkItems []store.WorkItem `json:"workItems"`
	Forecasts []store.Forecast `json:"forecasts"`
}

// bundleDetail goes into forecasts.model_detail so the fixed run can be
// repeated: the whole bundle, the chosen option and this task's place in it.
type bundleDetail struct {
	Option    string       `json:"option"`
	TaskIndex int          `json:"task_index"`
	Tasks     []BundleTask `json:"tasks"`
	Options   [][]string   `json:"options"`
	// FirstFixed is false when the item already had a forecast (D2 keeps the first).
	FirstFixed bool `json:"first_fixed"`
}

type fixedBundleDetail struct {
	fixedDetail
	Bundle bundleDetail `json:"bundle"`
}

// FixBundle reruns the bundle with the request's seed (the numbers the user
// saw; client numbers are never trusted) and stores the chosen option in one
// transaction: new tasks become planned work, recorded ones move to their
// member, and every task gets a forecast.
//
// [추정] A recorded item may already have a fixed forecast. D2 reads
// only an item's first forecast (store.ListCheckedForecasts), so the new row
// is kept as a record and marked first_fixed=false — the baseline made before
// the work started is never replaced.
func (p *Planner) FixBundle(ctx context.Context, req BundleRequest, option string) (FixedBundle, error) {
	if req.Seed == nil {
		return FixedBundle{}, invalidInput("work.seed_required")
	}
	o := slices.Index(OptionLabels, option)
	if o < 0 || o >= len(req.Options) {
		return FixedBundle{}, invalidInput("work.option_required")
	}
	run, err := p.runBundle(ctx, req)
	if err != nil {
		return FixedBundle{}, err
	}
	prior, err := p.priorFixed(ctx, run.plan.Tasks)
	if err != nil {
		return FixedBundle{}, err
	}
	items, err := bundleRows(run, req, o, prior)
	if err != nil {
		return FixedBundle{}, err
	}
	ws, fs, err := p.Store.FixBundle(ctx, items)
	if err != nil {
		return FixedBundle{}, err
	}
	return FixedBundle{Plan: run.plan, Option: option, WorkItems: ws, Forecasts: fs}, nil
}

// priorFixed marks the recorded items that already have a forecast.
func (p *Planner) priorFixed(ctx context.Context, tasks []BundleTaskInfo) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range existingIDs(tasks) {
		have, err := p.Store.ListForecasts(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = len(have) > 0
	}
	return out, nil
}

// bundleRows builds, in task order, each item and its forecast.
func bundleRows(run *bundleRun, req BundleRequest, o int, prior map[string]bool) ([]store.FixItem, error) {
	byTask, queueBefore := taskForecasts(run, o)
	out := make([]store.FixItem, 0, len(run.plan.Tasks))
	for i, t := range run.plan.Tasks {
		member := req.Options[o][i]
		tf := byTask[i]
		row, err := forecastRow(member, tf, fixedBundleDetail{
			fixedDetail: fixedDetail{ModelDetail: tf.Detail, Source: "fixed", Start: run.plan.Start, StartOn: t.StartOn,
				Candidates: memberIDs(run.members[o]), Queue: queueBefore[i], Estimate: t.EstimateHours},
			Bundle: bundleDetail{Option: OptionLabels[o], TaskIndex: i, Tasks: plainTasks(run.plan.Tasks), Options: req.Options,
				FirstFixed: !prior[t.WorkItemID]},
		})
		if err != nil {
			return nil, err
		}
		item := store.FixItem{ExistingID: t.WorkItemID, Forecast: row}
		if t.WorkItemID == "" {
			item.New = &store.NewWorkItem{MemberID: member, TypeKey: t.TypeKey, Title: t.Title,
				EstimateHours: t.EstimateHours, EstimateBy: "me", Status: store.WorkPlanned}
		}
		out = append(out, item)
	}
	return out, nil
}

// taskForecasts finds each bundle task's forecast and what ran before it.
func taskForecasts(run *bundleRun, o int) (map[int]forecast.TaskForecast, map[int][]string) {
	byTask := map[int]forecast.TaskForecast{}
	queueBefore := map[int][]string{}
	for _, mf := range run.results[o].Members {
		queue := append([]string{}, run.queues[o][mf.MemberID]...)
		for _, tf := range mf.Tasks {
			if i, ok := bundleIndex(tf.TaskID); ok {
				byTask[i], queueBefore[i] = tf, slices.Clone(queue)
				queue = append(queue, tf.TaskID)
			}
		}
	}
	return byTask, queueBefore
}

func plainTasks(tasks []BundleTaskInfo) []BundleTask {
	out := make([]BundleTask, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, t.BundleTask)
	}
	return out
}

func memberIDs(ms []store.Member) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}
