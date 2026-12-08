package work

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

func (f *fixture) bundle(seed uint64) BundleRequest {
	tasks := []BundleTask{
		{Title: "결제 웹훅 재시도", TypeKey: f.backend.Key, EstimateHours: 12},
		{Title: "환불 API", TypeKey: f.backend.Key, EstimateHours: 8},
		{Title: "정산 배치", TypeKey: f.backend.Key, EstimateHours: 6},
	}
	m, h := f.minsu.ID, f.haneul.ID
	return BundleRequest{Tasks: tasks, Options: [][]string{{m, m, m}, {m, h, h}}, Seed: &seed}
}

func TestBundleSeedReproducesAndKeepsOptionOrder(t *testing.T) {
	f := newFixture(t)
	a, err := f.p.SimulateBundle(f.ctx, f.bundle(42))
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.p.SimulateBundle(f.ctx, f.bundle(42))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || a.Seed != 42 {
		t.Fatalf("same seed must give the same options:\n%+v\n%+v", a, b)
	}
	if len(a.Options) != 2 || a.Options[0].Label != "A" || a.Options[1].Label != "B" {
		t.Fatalf("options must stay in the order made: %+v", a.Options)
	}
	if names := []string{a.Options[1].Rows[0].Name, a.Options[1].Rows[1].Name}; !reflect.DeepEqual(names, []string{"민수", "하늘"}) {
		t.Fatalf("rows must be in name order: %v", names)
	}
}

// The team date is the latest member per run: with one member it equals
// that member's range; with two it is never earlier than either.
func TestBundleTeamDateIsLatestMember(t *testing.T) {
	f := newFixture(t)
	plan, err := f.p.SimulateBundle(f.ctx, f.bundle(7))
	if err != nil {
		t.Fatal(err)
	}
	a, b := plan.Options[0], plan.Options[1]
	if len(a.Rows) != 1 || a.TeamP50Date != a.Rows[0].P50Date || a.TeamP90Date != a.Rows[0].P90Date {
		t.Fatalf("one-member option: team %s/%s, row %+v", a.TeamP50Date, a.TeamP90Date, a.Rows)
	}
	if len(a.Rows[0].Tasks) != 3 || a.Rows[0].Tasks[2].P90Date != a.Rows[0].P90Date {
		t.Fatalf("tasks run in order, the last one is the member's finish: %+v", a.Rows[0].Tasks)
	}
	for _, r := range b.Rows {
		if b.TeamP50Date < r.P50Date || b.TeamP90Date < r.P90Date {
			t.Fatalf("team %s/%s earlier than %s %s/%s", b.TeamP50Date, b.TeamP90Date, r.Name, r.P50Date, r.P90Date)
		}
	}
}

func TestBundleHasNoRankOrScore(t *testing.T) {
	f := newFixture(t)
	plan, err := f.p.SimulateBundle(f.ctx, f.bundle(3))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(string(raw))
	for _, banned := range []string{"rank", "score", "recommend", "best", "mu", "sigma", "ratio"} {
		if strings.Contains(low, `"`+banned) {
			t.Fatalf("bundle JSON exposes %q: %s", banned, raw)
		}
	}
}

func TestFixBundleStoresChosenOption(t *testing.T) {
	f := newFixture(t)
	req := f.bundle(9)
	plan, err := f.p.SimulateBundle(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.p.FixBundle(f.ctx, req, "B")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Plan, plan) || len(out.WorkItems) != 3 || len(out.Forecasts) != 3 {
		t.Fatalf("fix must rerun the same plan and store 3 items: %+v", out)
	}
	want := []string{f.minsu.ID, f.haneul.ID, f.haneul.ID}
	for i, w := range out.WorkItems {
		fc := out.Forecasts[i]
		if w.MemberID != want[i] || w.Status != store.WorkPlanned || fc.WorkItemID == nil || *fc.WorkItemID != w.ID {
			t.Fatalf("item %d: %+v / %+v", i, w, fc)
		}
		if !strings.Contains(fc.ModelDetail, `"option":"B"`) || !strings.Contains(fc.ModelDetail, `"seed":9`) {
			t.Fatalf("model detail must record the option and seed: %s", fc.ModelDetail)
		}
	}
	if fc := out.Forecasts[2]; !strings.Contains(fc.ModelDetail, `"queue":["bundle-1"]`) {
		t.Fatalf("the third task runs after the second for 하늘: %s", fc.ModelDetail)
	}
	if _, err := f.p.FixBundle(f.ctx, req, "C"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an option that was not made must be refused: %v", err)
	}
}

func TestBundleRejectsBadInput(t *testing.T) {
	f := newFixture(t)
	req := f.bundle(1)
	req.Options = append(req.Options, req.Options[0], req.Options[0])
	if _, err := f.p.SimulateBundle(f.ctx, req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("four options: %v", err)
	}
	req = f.bundle(1)
	req.Options[1] = req.Options[1][:2]
	if _, err := f.p.SimulateBundle(f.ctx, req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing assignee: %v", err)
	}
}

// 공휴일 ("주말·공휴일(설정) 0"): days off push the range and show on
// the availability tab.
func TestHolidaysPushDatesAndShowInAvailability(t *testing.T) {
	f := newFixture(t)
	before, err := f.p.Simulate(f.ctx, f.request(5, f.minsu.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"2026-11-25", "2026-11-26", "2026-11-27", "2026-11-30", "2026-12-01"} {
		if _, err := f.st.AddHoliday(f.ctx, store.Holiday{Date: d, Name: "쉬는 날"}); err != nil {
			t.Fatal(err)
		}
	}
	after, err := f.p.Simulate(f.ctx, f.request(5, f.minsu.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !(after.Rows[0].P50Date > before.Rows[0].P50Date) || !(after.Rows[0].P90Date > before.Rows[0].P90Date) {
		t.Fatalf("holidays must push dates: %+v → %+v", before.Rows[0], after.Rows[0])
	}
	av, err := f.p.Availability(f.ctx, time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), 3)
	if err != nil {
		t.Fatal(err)
	}
	day := av[0].Days[1]
	if day.Workday || day.Hours != 0 || day.Holiday == nil || *day.Holiday != "쉬는 날" {
		t.Fatalf("holiday not shown: %+v", day)
	}
}

// R1b: a recorded planned item joins the bundle with its own title, type and
// estimate, leaves its owner's queue, and fixing moves it instead of making a
// new one. An item that already had a forecast keeps it as the D2 baseline.
func TestBundleWithRecordedItem(t *testing.T) {
	f := newFixture(t)
	w, err := f.st.CreateWorkItem(f.ctx, store.NewWorkItem{MemberID: f.minsu.ID, TypeKey: f.backend.Key, Title: "기록된 일",
		EstimateHours: 10, EstimateBy: "member", Status: store.WorkPlanned})
	if err != nil {
		t.Fatal(err)
	}
	seed := uint64(4)
	first, err := f.p.Fix(f.ctx, Request{WorkItemID: w.ID, Candidates: []string{f.minsu.ID}, Seed: &seed}, f.minsu.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := f.bundle(8)
	req.Tasks[1] = BundleTask{WorkItemID: w.ID, Title: "무시됨", EstimateHours: 99}
	plan, err := f.p.SimulateBundle(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Tasks[1]; got.Title != "기록된 일" || got.EstimateHours != 10 || got.WorkItemID != w.ID {
		t.Fatalf("recorded values must be used: %+v", got)
	}
	if r := plan.Options[0].Rows[0].Reasons; r[0] != "대기 중인 일 없음" {
		t.Fatalf("the bundled item must leave its owner's queue: %v", r)
	}
	f.st.SetClock(func() time.Time { return testNow.Add(time.Hour) }) // made_at orders forecasts
	out, err := f.p.FixBundle(f.ctx, req, "B")
	if err != nil {
		t.Fatal(err)
	}
	if moved := out.WorkItems[1]; moved.ID != w.ID || moved.MemberID != f.haneul.ID {
		t.Fatalf("the recorded item must move to 하늘: %+v", moved)
	}
	if !strings.Contains(out.Forecasts[1].ModelDetail, `"first_fixed":false`) || !strings.Contains(out.Forecasts[0].ModelDetail, `"first_fixed":true`) {
		t.Fatalf("first_fixed: %s / %s", out.Forecasts[1].ModelDetail, out.Forecasts[0].ModelDetail)
	}
	all, err := f.st.ListForecasts(f.ctx, w.ID)
	if err != nil || len(all) != 2 || all[0].ID != first.Forecast.ID {
		t.Fatalf("the first forecast stays first (D2 baseline): %+v %v", all, err)
	}
	items, err := f.st.ListWorkItems(f.ctx, store.WorkItemFilter{})
	if err != nil || len(items) != 3+3 {
		t.Fatalf("2 new + 1 moved on top of 3 done + 1 recorded: %d %v", len(items), err)
	}
	req.Tasks[2] = BundleTask{WorkItemID: w.ID}
	if _, err := f.p.SimulateBundle(f.ctx, req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the same item twice must be refused: %v", err)
	}
}

// 일마다 시작일: 늦게 시작하는 일은 그날 이후에 끝나고, 시작일이 없으면 전체 시작일(하위 호환).
func TestBundleTaskStartOnDelaysThatTask(t *testing.T) {
	f := newFixture(t)
	base := f.bundle(11)
	base.Start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	plain, err := f.p.SimulateBundle(f.ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	late := f.bundle(11)
	late.Start = base.Start
	late.Tasks[1].StartOn = "2026-12-21"
	got, err := f.p.SimulateBundle(f.ctx, late)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tasks[1].StartOn != "2026-12-21" || got.Tasks[0].StartOn != "" {
		t.Fatalf("screen must carry each task's start: %+v", got.Tasks)
	}
	a, b := plain.Options[0].Rows[0].Tasks, got.Options[0].Rows[0].Tasks
	if b[0].P90Date != a[0].P90Date {
		t.Fatalf("a task before the late one must not move: %s → %s", a[0].P90Date, b[0].P90Date)
	}
	if b[1].P50Date < "2026-12-21" || b[1].P90Date <= a[1].P90Date || b[2].P90Date <= a[2].P90Date {
		t.Fatalf("late task and those after it must finish later: %+v → %+v", a, b)
	}
	if got.Options[0].TeamP90Date <= plain.Options[0].TeamP90Date {
		t.Fatalf("team date follows: %s → %s", plain.Options[0].TeamP90Date, got.Options[0].TeamP90Date)
	}
	// 전체 시작일 이전이거나 같은 날이면 아무것도 안 바뀐다 — 예전 요청과 같은 결과.
	same := f.bundle(11)
	same.Start = base.Start
	same.Tasks[0].StartOn, same.Tasks[1].StartOn = "2026-12-01", "2026-11-20"
	again, err := f.p.SimulateBundle(f.ctx, same)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Options, plain.Options) {
		t.Fatalf("a start at or before the bundle's must change nothing:\n%+v\n%+v", again.Options, plain.Options)
	}
}

func TestBundleStartOnIsKeptWhenFixed(t *testing.T) {
	f := newFixture(t)
	req := f.bundle(13)
	req.Tasks[2].StartOn = "2026-12-14"
	out, err := f.p.FixBundle(f.ctx, req, "B")
	if err != nil {
		t.Fatal(err)
	}
	if fc := out.Forecasts[2]; !strings.Contains(fc.ModelDetail, `"start_on":"2026-12-14"`) || !strings.Contains(fc.ModelDetail, `"startOn":"2026-12-14"`) {
		t.Fatalf("the fixed record must keep the task's start so the run can be repeated: %s", fc.ModelDetail)
	}
	if fc := out.Forecasts[0]; strings.Contains(fc.ModelDetail, `"start_on"`) {
		t.Fatalf("a task without its own start records none: %s", fc.ModelDetail)
	}
	if out.Forecasts[2].P50Date < "2026-12-14" {
		t.Fatalf("the stored finish cannot be before the start: %s", out.Forecasts[2].P50Date)
	}
}

func TestBundleStartOnBadDateIsRefused(t *testing.T) {
	f := newFixture(t)
	req := f.bundle(1)
	req.Tasks[0].StartOn = "내일"
	if _, err := f.p.SimulateBundle(f.ctx, req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad start date: %v", err)
	}
}

func TestSimulateStartOnDelaysCandidate(t *testing.T) {
	f := newFixture(t)
	req := f.request(21, f.minsu.ID)
	plain, err := f.p.Simulate(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.StartOn = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	late, err := f.p.Simulate(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if late.Task.StartOn != "2026-12-21" || plain.Task.StartOn != "" || late.Start != plain.Start {
		t.Fatalf("start %q/%q, calendar start %s/%s", late.Task.StartOn, plain.Task.StartOn, late.Start, plain.Start)
	}
	if late.Rows[0].P50Date < "2026-12-21" || late.Rows[0].P90Date <= plain.Rows[0].P90Date {
		t.Fatalf("a later start must end later: %+v → %+v", plain.Rows[0], late.Rows[0])
	}
	req.StartOn = testNow.AddDate(0, 0, -3) // 이미 지난 날: 달라지지 않는다
	past, err := f.p.Simulate(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(past.Rows, plain.Rows) || past.Task.StartOn != "" {
		t.Fatalf("a start before today must change nothing: %+v", past.Rows)
	}
	fixed, err := f.p.Fix(f.ctx, func() Request {
		r := f.request(21, f.minsu.ID)
		r.StartOn = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
		return r
	}(), f.minsu.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fixed.Forecast.ModelDetail, `"start_on":"2026-12-21"`) {
		t.Fatalf("fix must record the start: %s", fixed.Forecast.ModelDetail)
	}
}
