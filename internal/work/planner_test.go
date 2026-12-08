package work

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/forecast"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// Wednesday 2026-11-25 09:00 UTC.
var testNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

type fixture struct {
	st      *store.SQLiteStore
	p       *Planner
	minsu   store.Member // has history
	haneul  store.Member // no history at all
	backend store.WorkType
	ctx     context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	f := &fixture{st: st, p: &Planner{Store: st, Now: func() time.Time { return testNow }}, ctx: ctx}
	f.haneul = f.member(t, "하늘")
	f.minsu = f.member(t, "민수")
	if f.backend, err = st.CreateWorkType(ctx, "백엔드 기능"); err != nil {
		t.Fatal(err)
	}
	for i, actual := range []float64{10, 14, 9} {
		f.done(t, f.minsu.ID, f.backend.Key, 8, actual, 10+i)
	}
	return f
}

func (f *fixture) member(t *testing.T, name string) store.Member {
	t.Helper()
	m, err := f.st.CreateMember(f.ctx, store.NewMember{DisplayName: name, MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *fixture) done(t *testing.T, member, typ string, est, actual float64, daysAgo int) store.WorkItem {
	t.Helper()
	fin := testNow.AddDate(0, 0, -daysAgo).UTC().Format(store.TimeLayout)
	w, err := f.st.CreateWorkItem(f.ctx, store.NewWorkItem{MemberID: member, TypeKey: typ, Title: "끝난 일", EstimateHours: est,
		EstimateBy: "me", Status: store.WorkDone, ActualHours: &actual, FinishedAt: &fin})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (f *fixture) request(seed uint64, candidates ...string) Request {
	return Request{Title: "결제 웹훅 재시도", TypeKey: f.backend.Key, EstimateHours: 12, Candidates: candidates, Seed: &seed}
}

func TestSimulateNameOrderAndTeamAverage(t *testing.T) {
	f := newFixture(t)
	plan, err := f.p.Simulate(f.ctx, f.request(7, f.haneul.ID, f.minsu.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{plan.Rows[0].Name, plan.Rows[1].Name}; !reflect.DeepEqual(got, []string{"민수", "하늘"}) {
		t.Fatalf("rows must be in name order, got %v", got)
	}
	minsu, haneul := plan.Rows[0], plan.Rows[1]
	if !haneul.History.TeamAverage || haneul.History.Text != TeamAverageText() {
		t.Fatalf("no-history member must start from the team average: %+v", haneul.History)
	}
	if minsu.History.TeamAverage || !strings.Contains(minsu.History.Text, "이 종류 이력 3건") || !minsu.History.LowHistory {
		t.Fatalf("member with 3 items: %+v", minsu.History)
	}
	if minsu.Reasons[0] != "대기 중인 일 없음" || plan.Notice != Notice() || plan.Start != "2026-11-25" {
		t.Fatalf("reasons %v notice %q start %s", minsu.Reasons, plan.Notice, plan.Start)
	}
	if minsu.P50Date > minsu.P90Date {
		t.Fatalf("P50 %s after P90 %s", minsu.P50Date, minsu.P90Date)
	}
}

// The screen gets dates and reasons only: no hours, μ or multiplier.
func TestSimulateHidesMultipliers(t *testing.T) {
	f := newFixture(t)
	plan, err := f.p.Simulate(f.ctx, f.request(7, f.minsu.ID))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan.Rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"mu", "sigma", "ratio", "hours", "rank", "score"} {
		if strings.Contains(strings.ToLower(string(raw)), `"`+banned) {
			t.Fatalf("row JSON exposes %q: %s", banned, raw)
		}
	}
}

func TestSimulateSeedReproduces(t *testing.T) {
	f := newFixture(t)
	a, err := f.p.Simulate(f.ctx, f.request(42, f.minsu.ID, f.haneul.ID))
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.p.Simulate(f.ctx, f.request(42, f.haneul.ID, f.minsu.ID)) // order of the request does not matter
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || a.Seed != 42 {
		t.Fatalf("same seed must give the same plan:\n%+v\n%+v", a, b)
	}
	random, err := f.p.Simulate(f.ctx, Request{Title: "x", TypeKey: f.backend.Key, EstimateHours: 4, Candidates: []string{f.minsu.ID}})
	if err != nil || random.Seed > MaxSeed {
		t.Fatalf("picked seed %d err %v", random.Seed, err)
	}
}

func TestFixStoresForecastForAssignee(t *testing.T) {
	f := newFixture(t)
	req := f.request(42, f.minsu.ID, f.haneul.ID)
	plan, err := f.p.Simulate(f.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	fixed, err := f.p.Fix(f.ctx, req, f.haneul.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fixed.Plan, plan) {
		t.Fatal("fix must rerun the plan the user saw")
	}
	if fixed.WorkItem.MemberID != f.haneul.ID || fixed.WorkItem.Status != store.WorkPlanned || fixed.WorkItem.Title != "결제 웹훅 재시도" {
		t.Fatalf("work item %+v", fixed.WorkItem)
	}
	rows, err := f.st.ListForecasts(f.ctx, fixed.WorkItem.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("forecasts %v %v", rows, err)
	}
	fc := rows[0]
	if fc.MemberID != f.haneul.ID || !(fc.P05Hours <= fc.P25Hours && fc.P25Hours <= fc.P50Hours && fc.P75Hours <= fc.P95Hours) ||
		!strings.HasPrefix(fc.P90Date, plan.Rows[1].P90Date) {
		t.Fatalf("forecast %+v vs row %+v", fc, plan.Rows[1])
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(fc.ModelDetail), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["seed"] != 42.0 || detail["basis"] != "team" || detail["source"] != "fixed" || detail["state_link"] != "none" {
		t.Fatalf("model detail %v", detail)
	}
}

func TestFixNeedsSeedAndCandidate(t *testing.T) {
	f := newFixture(t)
	req := f.request(1, f.minsu.ID)
	if _, err := f.p.Fix(f.ctx, req, f.haneul.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("assignee outside candidates: %v", err)
	}
	req.Seed = nil
	if _, err := f.p.Fix(f.ctx, req, f.minsu.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("fix without seed: %v", err)
	}
}

func TestQueueAndPlannedLeaveBecomeReasons(t *testing.T) {
	f := newFixture(t)
	if _, err := f.st.CreateWorkItem(f.ctx, store.NewWorkItem{MemberID: f.minsu.ID, TypeKey: f.backend.Key, Title: "앞의 일",
		EstimateHours: 18, EstimateBy: "me", Status: store.WorkPlanned}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CreateInterruption(f.ctx, store.NewInterruption{MemberID: f.minsu.ID, Kind: "leave",
		StartsOn: "2026-11-27T00:00:00.000Z", Planned: true}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.p.Simulate(f.ctx, f.request(3, f.minsu.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Rows[0].Reasons; !reflect.DeepEqual(got, []string{"먼저 끝낼 일 1건(18h)", "11/27 휴가"}) {
		t.Fatalf("reasons %v", got)
	}
}

func TestFlowWarningOverTwentyPercent(t *testing.T) {
	f := newFixture(t)
	h := 2.0 // 2h of 5h focus each workday = 40%
	if _, err := f.st.CreateInterruption(f.ctx, store.NewInterruption{MemberID: f.minsu.ID, Kind: "review_wait",
		StartsOn: "2026-10-27T00:00:00.000Z", EndsOn: strPtr("2026-11-25T00:00:00.000Z"), Hours: &h}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.p.Simulate(f.ctx, f.request(3, f.minsu.ID, f.haneul.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.FlowWarnings) != 1 || plan.FlowWarnings[0].Name != "민수" || !strings.Contains(plan.FlowWarnings[0].Text, "리뷰 대기 44h") {
		t.Fatalf("flow warnings %+v", plan.FlowWarnings)
	}
}

func strPtr(s string) *string { return &s }

func TestSnapshotOnStartOnce(t *testing.T) {
	f := newFixture(t)
	w, err := f.st.CreateWorkItem(f.ctx, store.NewWorkItem{MemberID: f.minsu.ID, TypeKey: f.backend.Key, Title: "시작",
		EstimateHours: 6, EstimateBy: "me", Status: store.WorkInProgress})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		got, err := f.p.SnapshotOnStart(f.ctx, w)
		if err != nil || got != want {
			t.Fatalf("call %d: saved=%v err=%v", i, got, err)
		}
	}
}

func TestCheckCountsCoverage(t *testing.T) {
	f := newFixture(t)
	for _, actual := range []float64{12, 200} { // one inside, one far outside the range
		req := f.request(5, f.minsu.ID)
		fixed, err := f.p.Fix(f.ctx, req, f.minsu.ID)
		if err != nil {
			t.Fatal(err)
		}
		done := store.WorkDone
		if _, _, err := f.st.UpdateWorkItem(f.ctx, fixed.WorkItem.ID, store.WorkItemPatch{Status: &done, ActualHours: &actual}); err != nil {
			t.Fatal(err)
		}
	}
	cov, err := f.p.Check(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cov.Overall.N != 2 || cov.Overall.In90 != 1 || !cov.SmallSample || len(cov.ByType) != 1 || cov.ByType[0].Label != "백엔드 기능" {
		t.Fatalf("coverage %+v", cov)
	}
}

func TestRatiosForOneMember(t *testing.T) {
	f := newFixture(t)
	ratios, err := f.p.Ratios(f.ctx, f.minsu.ID)
	if err != nil || len(ratios) != 1 || ratios[0].Count != 3 || ratios[0].Ratio <= 1 {
		t.Fatalf("ratios %+v %v", ratios, err)
	}
	if _, err := f.p.Ratios(f.ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
}

// 끝난 지 180일 지난 일은 D2 계산에서 빠지고(기록은 남음) 건수만 따로 센다.
func TestCheckLeavesOutWorkOlderThan180Days(t *testing.T) {
	f := newFixture(t)
	ids := []string{}
	for _, actual := range []float64{12, 13} {
		fixed, err := f.p.Fix(f.ctx, f.request(5, f.minsu.ID), f.minsu.ID)
		if err != nil {
			t.Fatal(err)
		}
		done := store.WorkDone
		if _, _, err := f.st.UpdateWorkItem(f.ctx, fixed.WorkItem.ID, store.WorkItemPatch{Status: &done, ActualHours: &actual}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, fixed.WorkItem.ID)
	}
	old := testNow.AddDate(0, 0, -181).Format(store.TimeLayout)
	if _, err := f.st.DB().Exec(`UPDATE work_items SET finished_at = ? WHERE id = ?`, old, ids[0]); err != nil {
		t.Fatal(err)
	}
	cov, err := f.p.Check(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cov.Overall.N != 1 || cov.Retired != 1 || cov.RetiredDays != 180 || len(cov.Items) != 1 || cov.Items[0].WorkItemID != ids[1] {
		t.Fatalf("coverage %+v, want the 181-day-old item left out and counted as retired", cov)
	}
	items, err := f.st.ListWorkItems(f.ctx, store.WorkItemFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range items {
		if w.CalcExcluded != (w.ID == ids[0]) {
			t.Fatalf("item %s calcExcluded %v", w.ID, w.CalcExcluded)
		}
	}
	if store.WorkCalcDays != forecast.DefaultHistoryWindowDays {
		t.Fatal("계산 제외 날 수와 forecast.Fit 이력 창이 달라요")
	}
}

// testDev: allocation runs on dev members only (011 직군).
var testDev = store.JobDev

// The allocation notice and row texts follow the server language; the English
// notice keeps the meaning (an estimate, not for evaluation).
func TestNoticeLanguage(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	if n := Notice(); !strings.Contains(n, "estimate to help with allocation") || !strings.Contains(n, "Do not use it for evaluation") {
		t.Errorf("notice %q", n)
	}
	if TeamAverageText() != "No history yet (starting from the team average)" || kindLabel("review_wait") != "review wait" {
		t.Errorf("texts %q %q", TeamAverageText(), kindLabel("review_wait"))
	}
	t.Setenv(i18n.EnvLang, "ko")
	if !strings.Contains(Notice(), "이 범위는 배분을 돕는 추정이에요") {
		t.Errorf("notice %q", Notice())
	}
}
