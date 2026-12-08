package forecast

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// Synthetic truth (검증): 3 people × 3 types, log ratio
// x = a_p + b_k + σ·ε. [추정] Biases span roughly ×0.8~×1.6 and σ = 0.4,
// a plausible spread for estimate error; the test checks calibration, not
// these particular numbers.
var (
	synthMemberBias = []float64{-0.1, 0.2, 0.45}
	synthTypeBias   = []float64{0, 0.15, -0.2}
)

const (
	synthSigma     = 0.4
	synthItems     = 60   // history items per trial (사람 3, 종류 3, 일 60)
	synthTestItems = 60   // fresh items scored per trial
	synthTrials    = 20   // independent histories
	synthSeed      = 2026 // data seed; the simulation seed is derived per trial
)

type synthItem struct {
	member, typ int
	estimate    float64
	actual      float64
}

func synthDraw(r *rand.Rand) synthItem {
	it := synthItem{member: r.IntN(3), typ: r.IntN(3), estimate: 2 + 14*r.Float64()}
	x := synthMemberBias[it.member] + synthTypeBias[it.typ] + synthSigma*r.NormFloat64()
	it.actual = it.estimate * math.Exp(x)
	return it
}

// synthHistory returns n finished items spread over the 180-day window.
func synthHistory(r *rand.Rand, n int) ([]Observation, []synthItem) {
	obs := make([]Observation, n)
	items := make([]synthItem, n)
	for i := range obs {
		it := synthDraw(r)
		items[i] = it
		obs[i] = Observation{
			ID:            fmt.Sprintf("h%d", i),
			MemberID:      fmt.Sprintf("p%d", it.member),
			TypeKey:       fmt.Sprintf("t%d", it.typ),
			EstimateHours: it.estimate,
			ActualHours:   it.actual,
			FinishedAt:    testNow.AddDate(0, 0, -r.IntN(DefaultHistoryWindowDays)),
		}
	}
	return obs, items
}

// scoreTrial fits one history and scores fresh items against P05–P95 and
// P25–P75 of the simulated hours.
func scoreTrial(t *testing.T, r *rand.Rand, seed uint64) (in90, in50, n int) {
	t.Helper()
	obs, _ := synthHistory(r, synthItems)
	md, err := Fit(obs, testNow, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	tests := make([]synthItem, synthTestItems)
	plans := make([]MemberPlan, 3)
	for p := range plans {
		plans[p] = MemberPlan{MemberID: fmt.Sprintf("p%d", p), Calendar: weekCalendar(testNow)}
	}
	for i := range tests {
		it := synthDraw(r)
		tests[i] = it
		plans[it.member].Tasks = append(plans[it.member].Tasks,
			Task{ID: fmt.Sprintf("x%d", i), TypeKey: fmt.Sprintf("t%d", it.typ), EstimateHours: it.estimate})
	}
	res, err := md.Simulate(plans, SimOptions{Seed: seed})
	if err != nil {
		t.Fatal(err)
	}
	next := make([]int, 3)
	for _, it := range tests {
		q := res.Members[it.member].Tasks[next[it.member]].Hours
		next[it.member]++
		if it.actual >= q.P05 && it.actual <= q.P95 {
			in90++
		}
		if it.actual >= q.P25 && it.actual <= q.P75 {
			in50++
		}
	}
	return in90, in50, len(tests)
}

func TestCoverageSyntheticLogNormal(t *testing.T) {
	r := rand.New(rand.NewPCG(synthSeed, synthSeed))
	var in90, in50, total int
	for trial := range synthTrials {
		a, b, n := scoreTrial(t, r, uint64(synthSeed+trial))
		in90, in50, total = in90+a, in50+b, total+n
	}
	c90 := float64(in90) / float64(total)
	c50 := float64(in50) / float64(total)
	t.Logf("[실측] 90%% 구간(P05~P95) 포함률 %.1f%% (%d/%d), 50%% 구간(P25~P75) %.1f%% — 데이터 시드 %d, 시행 %d × (이력 %d건 → 새 일 %d건), 회차 %d, σ_true %.1f",
		100*c90, in90, total, 100*c50, synthSeed, synthTrials, synthItems, synthTestItems, DefaultRuns, synthSigma)
	if c90 < 0.85 || c90 > 0.95 {
		t.Fatalf("90%% coverage %.3f outside 0.85–0.95", c90)
	}
}
