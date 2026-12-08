package forecast

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

var testNow = time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) // a Wednesday

func ob(member, typ string, ratio float64, ageDays int) Observation {
	return Observation{
		ID:            fmt.Sprintf("%s-%s-%v-%d", member, typ, ratio, ageDays),
		MemberID:      member,
		TypeKey:       typ,
		EstimateHours: 4,
		ActualHours:   4 * ratio,
		FinishedAt:    testNow.AddDate(0, 0, -ageDays),
	}
}

func repeat(n int, o Observation) []Observation {
	out := make([]Observation, n)
	for i := range out {
		out[i] = o
		out[i].ID = fmt.Sprintf("%s#%d", o.ID, i)
	}
	return out
}

func mustFit(t *testing.T, obs []Observation) *Model {
	t.Helper()
	md, err := Fit(obs, testNow, DefaultParams())
	if err != nil {
		t.Fatalf("Fit: %v", err)
	}
	return md
}

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %.12f, want %.12f", name, got, want)
	}
}

func TestColdStartNoHistory(t *testing.T) {
	e := mustFit(t, nil).Estimate("a", "backend")
	near(t, "mu", e.Mu, math.Log(1.35))
	near(t, "mu0", e.Mu0, math.Log(1.35))
	near(t, "sigma", e.Sigma, 0.6)
	near(t, "tau", e.Tau, 0.6/math.Sqrt(DefaultKappa))
	if e.Basis != BasisDefault || !e.StartsFromTeamAverage() || !e.LowHistory || e.NPK != 0 {
		t.Fatalf("unexpected cold start estimate %+v", e)
	}
}

// Team: b/k ratio 2 ×4, b/j ratio 1 ×4, c/k ratio 1 ×4, all today (ω = 1).
func coldStartTeam(t *testing.T) *Model {
	var obs []Observation
	obs = append(obs, repeat(4, ob("b", "k", 2, 0))...)
	obs = append(obs, repeat(4, ob("b", "j", 1, 0))...)
	obs = append(obs, repeat(4, ob("c", "k", 1, 0))...)
	return mustFit(t, obs)
}

func TestColdStartTeamAverage(t *testing.T) {
	md := coldStartTeam(t)
	m := 4 * math.Log(2) / 12
	mk := (8*(math.Log(2)/2) + DefaultKappaT*m) / (8 + DefaultKappaT)
	near(t, "team mean", md.TeamMean(), m)

	e := md.Estimate("a", "k") // a has no history at all
	near(t, "mu (=m_k)", e.Mu, mk)
	near(t, "sigma", e.Sigma, 0.6) // cold start keeps 0.6 even with σ0 from data
	if e.Basis != BasisTeam || !e.StartsFromTeamAverage() {
		t.Fatalf("basis = %s, want team (팀 평균으로 시작)", e.Basis)
	}
}

func TestColdStartOwnOverall(t *testing.T) {
	md := coldStartTeam(t)
	m := 4 * math.Log(2) / 12
	mb := (8*(math.Log(2)/2) + DefaultKappaP*m) / (8 + DefaultKappaP)
	e := md.Estimate("b", "new-type") // b has history, not for this type
	near(t, "mu (=m_p + m_new − m)", e.Mu, mb)
	near(t, "sigma", e.Sigma, 0.6)
	if e.Basis != BasisOwnOverall || e.StartsFromTeamAverage() {
		t.Fatalf("basis = %s, want own_overall", e.Basis)
	}
}

// kappaModel: member a/k has n items of ratio e^0.5 today; member b/j has
// 3 items of ratio 1, so μ0 for a/k differs from x̄_ak.
func kappaModel(t *testing.T, n int) *Model {
	obs := repeat(n, ob("a", "k", math.Exp(0.5), 0))
	obs = append(obs, repeat(3, ob("b", "j", 1, 0))...)
	return mustFit(t, obs)
}

func TestKappaShrinkage(t *testing.T) {
	cases := []struct {
		name string
		n    int
		// share of the way from μ0 to x̄ = n/(n+κ)
		wantShare float64
	}{
		{"n=1", 1, 1.0 / 4},
		{"n=κ is the midpoint", 3, 0.5},
		{"n=6", 6, 6.0 / 9},
		{"n=300 nearly own mean", 300, 300.0 / 303},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := kappaModel(t, tc.n).Estimate("a", "k")
			near(t, "share", (e.Mu-e.Mu0)/(0.5-e.Mu0), tc.wantShare)
			// s²_pk = 0, so σ² = κσ0²/(n+κ); σ0 = 0.6 when the team has < 10 items.
			sigma0 := 0.6
			if tc.n+3 >= DefaultMinTeamForSigma0 {
				sigma0 = e.Sigma0
			}
			near(t, "sigma", e.Sigma, math.Sqrt(DefaultKappa*sigma0*sigma0/(float64(tc.n)+DefaultKappa)))
		})
	}
}

func TestEBSThreshold(t *testing.T) {
	cases := []struct {
		name    string
		obs     []Observation
		wantEBS bool
	}{
		{"5 fresh items", repeat(5, ob("a", "k", 1.2, 0)), false},
		{"6 fresh items", repeat(6, ob("a", "k", 1.2, 0)), true},
		{"6 items 90 days old (n = 3)", repeat(6, ob("a", "k", 1.2, 90)), false},
		{"12 items 90 days old (n = 6)", repeat(12, ob("a", "k", 1.2, 90)), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			md := mustFit(t, tc.obs)
			e := md.Estimate("a", "k")
			s := newSampler(e, DefaultParams(), 1)
			if got := s.lambda > 0; got != tc.wantEBS {
				t.Fatalf("EBS = %v (n_pk %.3f), want %v", got, e.NPK, tc.wantEBS)
			}
			if e.LowHistory == tc.wantEBS {
				t.Fatalf("LowHistory = %v with n_pk %.3f", e.LowHistory, e.NPK)
			}
			if tc.wantEBS {
				near(t, "lambda", s.lambda, e.NPK/(e.NPK+DefaultKappa))
			}
		})
	}
}

func TestWindowWeightAndOutliers(t *testing.T) {
	obs := []Observation{
		ob("a", "k", 1, 90),  // ω = 0.5
		ob("a", "k", 1, 180), // ω = 0.25, last day inside the window
		ob("a", "k", 1, 181), // outside the window: ignored, not reported
		ob("a", "k", 8, 0),   // |x| = ln 8: kept
		ob("a", "k", 8.5, 0), // outlier
		ob("a", "k", 0.1, 0), // outlier on the fast side
		{ID: "bad", MemberID: "a", TypeKey: "k", EstimateHours: 0, ActualHours: 3, FinishedAt: testNow},
	}
	md := mustFit(t, obs)
	e := md.Estimate("a", "k")
	near(t, "n_pk", e.NPK, 0.5+0.25+1)
	if e.CountPK != 3 {
		t.Fatalf("count = %d, want 3", e.CountPK)
	}
	ex := md.Excluded()
	want := []ExcludeReason{ExcludeOutlier, ExcludeOutlier, ExcludeInvalid}
	if len(ex) != len(want) {
		t.Fatalf("excluded = %+v", ex)
	}
	for i, r := range want {
		if ex[i].Reason != r {
			t.Fatalf("excluded[%d] = %+v, want %s", i, ex[i], r)
		}
	}
}

func weekCalendar(start time.Time) Calendar {
	return Calendar{Start: start, FocusHoursPerDay: 5}
}

func syntheticModel(t *testing.T) *Model {
	r := rand.New(rand.NewPCG(7, 7))
	obs, _ := synthHistory(r, 60)
	return mustFit(t, obs)
}

func twoMemberPlan() []MemberPlan {
	start := testNow
	return []MemberPlan{
		{MemberID: "p0", Calendar: weekCalendar(start), Tasks: []Task{
			{ID: "q1", TypeKey: "t0", EstimateHours: 6},
			{ID: "x", TypeKey: "t1", EstimateHours: 10},
		}},
		{MemberID: "p1", Calendar: weekCalendar(start), Tasks: []Task{
			{ID: "y", TypeKey: "t2", EstimateHours: 16},
		}},
	}
}

func TestSeedReproducible(t *testing.T) {
	a, err := syntheticModel(t).Simulate(twoMemberPlan(), SimOptions{Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	b, err := syntheticModel(t).Simulate(twoMemberPlan(), SimOptions{Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same inputs and seed gave different results")
	}
	c, err := syntheticModel(t).Simulate(twoMemberPlan(), SimOptions{Seed: 43})
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(a.Members[0].Tasks[0].Hours, c.Members[0].Tasks[0].Hours) {
		t.Fatal("different seeds gave identical draws")
	}
	if a.Runs != DefaultRuns || a.Members[0].Tasks[0].Detail.Seed != 42 {
		t.Fatalf("runs/seed not recorded: %d, %+v", a.Runs, a.Members[0].Tasks[0].Detail)
	}
}

func TestTeamDateIsLatestMember(t *testing.T) {
	res, err := syntheticModel(t).Simulate(twoMemberPlan(), SimOptions{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range res.Members {
		if res.TeamP50Date.Before(m.P50Date) || res.TeamP90Date.Before(m.P90Date) {
			t.Fatalf("team %v/%v earlier than member %s %v/%v",
				res.TeamP50Date, res.TeamP90Date, m.MemberID, m.P50Date, m.P90Date)
		}
	}
	q, x := res.Members[0].Tasks[0], res.Members[0].Tasks[1]
	if x.P50Date.Before(q.P50Date) {
		t.Fatal("queued work must finish before the next task")
	}
}

func stateRun(t *testing.T, md *Model, state StateLink) TaskForecast {
	t.Helper()
	plan := []MemberPlan{{MemberID: "p0", State: state, Calendar: weekCalendar(testNow),
		Tasks: []Task{{ID: "x", TypeKey: "t0", EstimateHours: 8}}}}
	res, err := md.Simulate(plan, SimOptions{Seed: 9, Runs: 20000})
	if err != nil {
		t.Fatal(err)
	}
	return res.Members[0].Tasks[0]
}

func TestStateLinkWidensSigmaOnly(t *testing.T) {
	md := syntheticModel(t)
	base := stateRun(t, md, StateNone)
	wide := stateRun(t, md, StateWidened)
	off := stateRun(t, md, StateDisabled)

	near(t, "mu fixed", wide.Detail.Mu, base.Detail.Mu)
	if math.Abs(wide.Hours.P50/base.Hours.P50-1) > 0.03 {
		t.Fatalf("P50 moved: %.3f → %.3f", base.Hours.P50, wide.Hours.P50)
	}
	baseW := math.Log(base.Hours.P95 / base.Hours.P05)
	wideW := math.Log(wide.Hours.P95 / wide.Hours.P05)
	if r := wideW / baseW; r < 1.2 || r > 1.4 {
		t.Fatalf("log width ratio = %.3f, want ≈ 1.3", r)
	}
	if off.Hours != base.Hours || off.Detail.StateLink != StateDisabled || off.Detail.SigmaFactor != 1 {
		t.Fatalf("disabled must match none and be recorded: %+v", off.Detail)
	}
	if wide.Detail.StateLink != StateWidened || wide.Detail.SigmaFactor != DefaultStateSigmaFactor {
		t.Fatalf("widened not recorded: %+v", wide.Detail)
	}
	t.Logf("state link: P50 %.2fh → %.2fh, log(P95/P05) %.3f → %.3f", base.Hours.P50, wide.Hours.P50, baseW, wideW)
}

func TestCalendarWalk(t *testing.T) {
	mon := time.Date(2026, 11, 23, 9, 30, 0, 0, time.UTC)
	cal := Calendar{
		Start: mon, FocusHoursPerDay: 5,
		WorkWeek: WorkWeek{Holidays: []time.Time{time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}},
		Planned: []Interruption{
			{Kind: KindLeave, StartsOn: mon.AddDate(0, 0, 2)},            // Wed: whole day
			{Kind: KindOncall, StartsOn: mon.AddDate(0, 0, 4), Hours: 2}, // Fri: 3h left
			{Kind: KindOther, StartsOn: mon.AddDate(0, 0, 7), Hours: 9},  // never below 0
		},
	}
	base := cal.baseCapacity()
	want := []float64{5, 5, 0, 5, 3, 0, 0, 0, 5}
	for d, w := range want {
		if base[d] != w {
			t.Fatalf("day %d capacity = %v, want %v (all %v)", d, base[d], w, base[:9])
		}
	}
	r := rand.New(rand.NewPCG(1, 1))
	w := newCalWalk(base, nil, r)
	steps := []struct {
		h       float64
		wantDay int
	}{{12, 3}, {3, 3}, {1, 4}, {3, 8}}
	for _, s := range steps {
		d, err := w.consume(s.h, r)
		if err != nil || d != s.wantDay {
			t.Fatalf("consume(%v) = %d, %v; want day %d", s.h, d, err, s.wantDay)
		}
	}
}

func TestCalendarUnplannedRatios(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	base := []float64{4, 4, 4}
	w := newCalWalk(base, []float64{0.5}, r)
	if d, err := w.consume(4, r); err != nil || d != 1 {
		t.Fatalf("half capacity: day %d, %v; want 1", d, err)
	}
	w = newCalWalk(base, []float64{1}, r)
	if _, err := w.consume(1, r); !errors.Is(err, ErrNoCapacity) {
		t.Fatalf("err = %v, want ErrNoCapacity", err)
	}
}

func TestUnplannedRatios(t *testing.T) {
	until := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC) // Saturday
	ins := []Interruption{
		{Kind: KindIncident, StartsOn: until.AddDate(0, 0, -2), Hours: 2},              // Thu
		{Kind: KindLeave, StartsOn: until.AddDate(0, 0, -1)},                           // Fri (sick)
		{Kind: KindOncall, StartsOn: until.AddDate(0, 0, -5), Hours: 3, Planned: true}, // Mon, planned
	}
	got, err := UnplannedRatios(ins, 4, until, 7, WorkWeek{})
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{0, 0, 0, 0.5, 1} // Mon..Fri
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ratios = %v, want %v", got, want)
	}
	if _, err := UnplannedRatios(nil, 0, until, 7, WorkWeek{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
}

func TestInvalidInputs(t *testing.T) {
	md := mustFit(t, nil)
	good := Calendar{Start: testNow, FocusHoursPerDay: 5}
	cases := []struct {
		name string
		plan MemberPlan
		want error
	}{
		{"zero estimate", MemberPlan{MemberID: "a", Calendar: good, Tasks: []Task{{TypeKey: "k"}}}, ErrInvalidInput},
		{"no type", MemberPlan{MemberID: "a", Calendar: good, Tasks: []Task{{EstimateHours: 1}}}, ErrInvalidInput},
		{"no member", MemberPlan{Calendar: good}, ErrInvalidInput},
		{"zero focus", MemberPlan{MemberID: "a", Calendar: Calendar{Start: testNow}}, ErrInvalidInput},
		{"ratio > 1", MemberPlan{MemberID: "a", Calendar: Calendar{Start: testNow, FocusHoursPerDay: 5, UnplannedRatios: []float64{1.5}}}, ErrInvalidInput},
		{"leave forever", MemberPlan{MemberID: "a", Calendar: Calendar{Start: testNow, FocusHoursPerDay: 5,
			Planned: []Interruption{{Kind: KindLeave, StartsOn: testNow, EndsOn: testNow.AddDate(20, 0, 0)}}},
			Tasks: []Task{{TypeKey: "k", EstimateHours: 1}}}, ErrNoCapacity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := md.Simulate([]MemberPlan{tc.plan}, SimOptions{Seed: 1, Runs: 10})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	p := DefaultParams()
	p.Kappa = 0
	if _, err := Fit(nil, testNow, p); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Fit with κ=0: err = %v", err)
	}
	if _, err := Fit([]Observation{{ID: "x"}}, testNow, DefaultParams()); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Fit without member: err = %v", err)
	}
}

// R1 배분안: the team date is the quantile of the per-run latest member,
// recomputed here from the raw draws of the same seeded stream.
func TestTeamDateMatchesPerRunMaximum(t *testing.T) {
	md := syntheticModel(t)
	plans := twoMemberPlan()
	const seed, runs = 11, 500
	res, err := md.Simulate(plans, SimOptions{Seed: seed, Runs: runs})
	if err != nil {
		t.Fatal(err)
	}
	mrs, err := md.prepare(plans, runs)
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(seed, seedStream))
	for s := range runs {
		if err := runOnce(mrs, s, r); err != nil {
			t.Fatal(err)
		}
	}
	maxDays := make([]int, runs)
	for _, mr := range mrs {
		last := mr.days[len(mr.days)-1]
		for s := range runs {
			maxDays[s] = max(maxDays[s], last[s])
		}
	}
	slices.Sort(maxDays)
	want50 := testNow.AddDate(0, 0, maxDays[runs/2-1])
	want90 := testNow.AddDate(0, 0, maxDays[runs*9/10-1])
	if !res.TeamP50Date.Equal(dateOf(want50)) || !res.TeamP90Date.Equal(dateOf(want90)) {
		t.Fatalf("team %v/%v, per-run max gives %v/%v", res.TeamP50Date, res.TeamP90Date, want50, want90)
	}
}

func TestHolidayPushesFinish(t *testing.T) {
	md := syntheticModel(t)
	plan := func(holidays []time.Time) []MemberPlan {
		cal := weekCalendar(testNow)
		cal.Holidays = holidays
		return []MemberPlan{{MemberID: "p0", Calendar: cal, Tasks: []Task{{ID: "x", TypeKey: "t0", EstimateHours: 12}}}}
	}
	base, err := md.Simulate(plan(nil), SimOptions{Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	var hs []time.Time
	for d := range 7 {
		hs = append(hs, testNow.AddDate(0, 0, d))
	}
	off, err := md.Simulate(plan(hs), SimOptions{Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !off.TeamP50Date.After(base.TeamP50Date) || !off.TeamP90Date.After(base.TeamP90Date) {
		t.Fatalf("holidays must push dates: %v/%v → %v/%v", base.TeamP50Date, base.TeamP90Date, off.TeamP50Date, off.TeamP90Date)
	}
}

// 일마다 시작일: 늦은 시작은 끝나는 날을 늦추고, 시작일이 없거나 이미 지난 날이면 같은 시드로 같은 결과.
func TestTaskNotBeforeDelaysFinish(t *testing.T) {
	md := syntheticModel(t)
	plan := func(nb time.Time) []MemberPlan {
		return []MemberPlan{{MemberID: "p0", Calendar: weekCalendar(testNow), Tasks: []Task{
			{ID: "x", TypeKey: "t0", EstimateHours: 10, NotBefore: nb},
		}}}
	}
	base, err := md.Simulate(plan(time.Time{}), SimOptions{Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	late := testNow.AddDate(0, 0, 14) // two weeks later
	delayed, err := md.Simulate(plan(late), SimOptions{Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	b, d := base.Members[0].Tasks[0], delayed.Members[0].Tasks[0]
	if d.P50Date.Before(late) || d.P90Date.Before(late) {
		t.Fatalf("the task cannot finish before it starts: start %v, got %v / %v", late, d.P50Date, d.P90Date)
	}
	if !d.P50Date.After(b.P50Date) || !d.P90Date.After(b.P90Date) {
		t.Fatalf("a later start must move the finish: %v/%v → %v/%v", b.P50Date, b.P90Date, d.P50Date, d.P90Date)
	}
	if !reflect.DeepEqual(b.Hours, d.Hours) {
		t.Fatalf("a start date changes days, not the hours drawn: %+v vs %+v", b.Hours, d.Hours)
	}
}

// 시작일이 달력 시작과 같거나 이르면 아무것도 바뀌지 않는다(하위 호환): 시드도 그대로 이어진다.
func TestTaskNotBeforeAtOrBeforeStartChangesNothing(t *testing.T) {
	md := syntheticModel(t)
	plan := func(nb time.Time) []MemberPlan {
		p := twoMemberPlan()
		p[0].Tasks[1].NotBefore = nb
		return p
	}
	base, err := md.Simulate(plan(time.Time{}), SimOptions{Seed: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, nb := range []time.Time{testNow, testNow.AddDate(0, 0, -30)} {
		got, err := md.Simulate(plan(nb), SimOptions{Seed: 9})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(base, got) {
			t.Fatalf("NotBefore %v must not change a run that already started", nb)
		}
	}
}

// 한 사람 줄에서 앞 일은 그대로, 늦은 시작은 그 일과 뒤따르는 일만 미룬다.
func TestTaskNotBeforeOnlyMovesItselfAndLaterTasks(t *testing.T) {
	md := syntheticModel(t)
	plan := func(nb time.Time) []MemberPlan {
		return []MemberPlan{{MemberID: "p0", Calendar: weekCalendar(testNow), Tasks: []Task{
			{ID: "a", TypeKey: "t0", EstimateHours: 5},
			{ID: "b", TypeKey: "t0", EstimateHours: 5, NotBefore: nb},
			{ID: "c", TypeKey: "t0", EstimateHours: 5},
		}}}
	}
	base, _ := md.Simulate(plan(time.Time{}), SimOptions{Seed: 3})
	late := testNow.AddDate(0, 0, 21)
	got, err := md.Simulate(plan(late), SimOptions{Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	bt, gt := base.Members[0].Tasks, got.Members[0].Tasks
	if !gt[0].P90Date.Equal(bt[0].P90Date) {
		t.Fatalf("the task before the late one must not move: %v → %v", bt[0].P90Date, gt[0].P90Date)
	}
	if gt[1].P50Date.Before(late) || !gt[2].P50Date.After(bt[2].P50Date) || gt[2].P50Date.Before(gt[1].P50Date) {
		t.Fatalf("late task and the one after it must move: %+v", gt)
	}
}

func TestTaskNotBeyondHorizonIsInvalid(t *testing.T) {
	md := syntheticModel(t)
	plans := []MemberPlan{{MemberID: "p0", Calendar: weekCalendar(testNow), Tasks: []Task{
		{ID: "x", TypeKey: "t0", EstimateHours: 5, NotBefore: testNow.AddDate(0, 0, MaxHorizonDays+1)},
	}}}
	if _, err := md.Simulate(plans, SimOptions{Seed: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("a start beyond the horizon must be refused: %v", err)
	}
}
