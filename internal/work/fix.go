package work

import (
	"context"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/store"
)

// Fixed is the outcome of "결과 고정".
type Fixed struct {
	Plan     Plan           `json:"plan"`
	WorkItem store.WorkItem `json:"workItem"`
	Forecast store.Forecast `json:"forecast"`
}

// Fix reruns the simulation with the request's seed — the same inputs give
// the same numbers the user saw — and stores the chosen member's forecast
// for D2. A new item is created as planned for that member; an existing
// planned item moves to them.
func (p *Planner) Fix(ctx context.Context, req Request, assigneeID string) (Fixed, error) {
	if req.Seed == nil {
		return Fixed{}, invalidInput("work.seed_required")
	}
	run, err := p.run(ctx, req)
	if err != nil {
		return Fixed{}, err
	}
	idx := -1
	for i, row := range run.plan.Rows {
		if row.MemberID == assigneeID {
			idx = i
		}
	}
	if idx < 0 {
		return Fixed{}, invalidInput("work.assignee_from_candidates")
	}
	mf := run.result.Members[idx]
	tf := mf.Tasks[len(mf.Tasks)-1]
	row, err := forecastRow(assigneeID, tf, fixedDetail{
		ModelDetail: tf.Detail, Source: "fixed", Start: run.plan.Start, StartOn: run.task.StartOn,
		Candidates: candidateIDs(run.plan), Queue: run.queues[assigneeID], Estimate: run.task.EstimateHours,
	})
	if err != nil {
		return Fixed{}, err
	}
	var item *store.NewWorkItem
	existing := ""
	if run.task.WorkItemID != nil {
		existing = *run.task.WorkItemID
	} else {
		item = &store.NewWorkItem{MemberID: assigneeID, TypeKey: run.task.TypeKey, Title: run.task.Title,
			EstimateHours: run.task.EstimateHours, EstimateBy: run.task.EstimateBy, Status: store.WorkPlanned}
	}
	w, f, err := p.Store.FixAssignment(ctx, item, existing, row)
	if err != nil {
		return Fixed{}, err
	}
	return Fixed{Plan: run.plan, WorkItem: w, Forecast: f}, nil
}

func candidateIDs(plan Plan) []string {
	out := make([]string, 0, len(plan.Rows))
	for _, r := range plan.Rows {
		out = append(out, r.MemberID)
	}
	return out
}

// SnapshotOnStart stores a forecast when work goes in progress without one
// ("일을 in_progress 로 바꾸는 순간"). Only other in-progress work
// runs ahead of it. It reports whether a snapshot was written.
func (p *Planner) SnapshotOnStart(ctx context.Context, w store.WorkItem) (bool, error) {
	have, err := p.Store.ListForecasts(ctx, w.ID)
	if err != nil || len(have) > 0 {
		return false, err
	}
	d, err := p.load(ctx)
	if err != nil {
		return false, err
	}
	if _, other := d.others[w.MemberID]; other {
		return false, nil // 배분 대상이 아닌 직군: D2 스냅숏을 남기지 않는다(직군)
	}
	m, ok := d.members[w.MemberID]
	if !ok {
		return false, store.ErrNotFound
	}
	model, err := p.fit(d)
	if err != nil {
		return false, err
	}
	today := p.today()
	cal, err := d.calendar(m, today, today)
	if err != nil {
		return false, err
	}
	var tasks []forecast.Task
	var queue []string
	for _, q := range d.queue(m.ID, w.ID) {
		if q.Status == store.WorkInProgress {
			tasks = append(tasks, forecast.Task{ID: q.ID, TypeKey: q.TypeKey, EstimateHours: q.EstimateHours})
			queue = append(queue, q.ID)
		}
	}
	tasks = append(tasks, forecast.Task{ID: w.ID, TypeKey: w.TypeKey, EstimateHours: w.EstimateHours})
	return p.saveStartSnapshot(ctx, model, w, forecast.MemberPlan{MemberID: m.ID, Calendar: cal, Tasks: tasks, State: d.state.link(m.ID, nil)}, queue)
}

func (p *Planner) saveStartSnapshot(ctx context.Context, model *forecast.Model, w store.WorkItem, plan forecast.MemberPlan, queue []string) (bool, error) {
	res, err := model.Simulate([]forecast.MemberPlan{plan}, forecast.SimOptions{Seed: pickSeed(nil)})
	if err != nil {
		return false, simulateError(err)
	}
	mf := res.Members[0]
	tf := mf.Tasks[len(mf.Tasks)-1]
	row, err := forecastRow(w.MemberID, tf, fixedDetail{
		ModelDetail: tf.Detail, Source: "started", Start: p.today().Format(DayLayout),
		Candidates: []string{w.MemberID}, Queue: queue, Estimate: w.EstimateHours,
	})
	if err != nil {
		return false, err
	}
	id := w.ID
	row.WorkItemID = &id
	if _, err := p.Store.SaveForecast(ctx, row); err != nil {
		return false, err
	}
	return true, nil
}
