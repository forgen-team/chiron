package forecast

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"time"
)

// StateLink is the state connection for one member's simulation. It is
// an option for S6.5-4: this package never reads state checks itself.
type StateLink string

const (
	// StateNone: no recent bad state check.
	StateNone StateLink = "none"
	// StateWidened: a recent bad state widens σ by StateSigmaFactor; μ is fixed.
	StateWidened StateLink = "widened"
	// StateDisabled: a recent bad state exists but the user chose "이번엔 끄기".
	// Same numbers as StateNone; recorded so forecasts.model_detail keeps it.
	StateDisabled StateLink = "disabled"
)

// Task is one work item in a member's queue. EstimateHours is the remaining
// focus-time estimate. [추정] For in-progress work the caller passes what is
// left; does not say how to split a started item, and the caller knows.
type Task struct {
	ID            string
	TypeKey       string
	EstimateHours float64
	// NotBefore is the first day the task may be worked on (zero = as soon as
	// the work queued before it is done). A task that starts later never
	// finishes earlier; a date at or before the calendar start changes
	// nothing, so requests without one run exactly as before.
	NotBefore time.Time
}

// MemberPlan is one member's ordered queue: in-progress and waiting work
// first, then the candidate item(s), consumed in this order.
type MemberPlan struct {
	MemberID string
	Calendar Calendar
	Tasks    []Task
	State    StateLink
}

// SimOptions fixes the random stream. Runs ≤ 0 uses Params.Runs.
type SimOptions struct {
	Seed uint64
	Runs int
}

// seedStream is the second PCG word. [추정] Any fixed constant works; it only
// has to stay the same so a stored seed reproduces the same draws.
const seedStream = 0x9e3779b97f4a7c15

// Quantiles are focus-hour percentiles for D2 (forecasts.p05..p95).
type Quantiles struct {
	P05, P25, P50, P75, P95 float64
}

// ModelDetail is the snapshot for forecasts.model_detail (JSON).
type ModelDetail struct {
	NPK         float64   `json:"n_pk"`
	CountPK     int       `json:"count_pk"`
	NP          float64   `json:"n_p"`
	NK          float64   `json:"n_k"`
	Mu0         float64   `json:"mu0"`
	Mu          float64   `json:"mu"`
	Sigma       float64   `json:"sigma"`
	Tau         float64   `json:"tau"`
	Sigma0      float64   `json:"sigma0"`
	Kappa       float64   `json:"kappa"`
	KappaT      float64   `json:"kappa_t"`
	KappaP      float64   `json:"kappa_p"`
	Basis       Basis     `json:"basis"`
	LowHistory  bool      `json:"low_history"`
	EBS         bool      `json:"ebs"`
	StateLink   StateLink `json:"state_link"`
	SigmaFactor float64   `json:"sigma_factor"`
	Seed        uint64    `json:"seed"`
	Runs        int       `json:"runs"`
}

// TaskForecast is the range for one task. Dates are the finish day (P50,
// P90) given everything queued before it.
type TaskForecast struct {
	TaskID   string
	TypeKey  string
	Estimate Estimate
	Hours    Quantiles
	P50Date  time.Time
	P90Date  time.Time
	Detail   ModelDetail
}

// MemberForecast keeps the input order; it carries no rank or score.
type MemberForecast struct {
	MemberID string
	Tasks    []TaskForecast
	P50Date  time.Time // last task finished
	P90Date  time.Time
}

// Result is a whole allocation. Team dates are, per run, the latest member's
// finish ([조사 f-1]).
type Result struct {
	Members     []MemberForecast
	TeamP50Date time.Time
	TeamP90Date time.Time
	Seed        uint64
	Runs        int
}

// memberRun holds one member's prepared inputs and per-run draws.
type memberRun struct {
	plan      MemberPlan
	base      []float64
	samplers  []sampler
	hours     [][]float64 // [task][run]
	days      [][]int     // [task][run]
	notBefore []int       // [task] first allowed day index from the calendar start (0 = no wait)
}

// Simulate runs the calendar Monte Carlo for every plan with one shared,
// seeded stream. Members and tasks are drawn in input order, so the same
// inputs and seed always give the same Result.
func (md *Model) Simulate(plans []MemberPlan, opt SimOptions) (Result, error) {
	runs := opt.Runs
	if runs <= 0 {
		runs = md.params.Runs
	}
	mrs, err := md.prepare(plans, runs)
	if err != nil {
		return Result{}, err
	}
	r := rand.New(rand.NewPCG(opt.Seed, seedStream))
	for s := range runs {
		if err := runOnce(mrs, s, r); err != nil {
			return Result{}, err
		}
	}
	res := Result{Seed: opt.Seed, Runs: runs}
	for _, mr := range mrs {
		res.Members = append(res.Members, md.summarize(mr, opt.Seed, runs))
	}
	if team := teamDays(mrs); team != nil {
		anchor := earliestStart(mrs)
		res.TeamP50Date = anchor.AddDate(0, 0, dayQuantile(team, 0.5))
		res.TeamP90Date = anchor.AddDate(0, 0, dayQuantile(team, 0.9))
	}
	return res, nil
}

func (md *Model) prepare(plans []MemberPlan, runs int) ([]*memberRun, error) {
	mrs := make([]*memberRun, 0, len(plans))
	for _, pl := range plans {
		if pl.MemberID == "" {
			return nil, fmt.Errorf("%w: plan needs a member id", ErrInvalidInput)
		}
		if err := pl.Calendar.validate(); err != nil {
			return nil, fmt.Errorf("member %q: %w", pl.MemberID, err)
		}
		mr := &memberRun{plan: pl, base: pl.Calendar.baseCapacity()}
		factor := md.sigmaFactor(pl.State)
		for _, t := range pl.Tasks {
			if !(t.EstimateHours > 0) || t.TypeKey == "" {
				return nil, fmt.Errorf("%w: task %q needs a type and estimate > 0", ErrInvalidInput, t.ID)
			}
			off, err := notBeforeDay(pl.Calendar.Start, t)
			if err != nil {
				return nil, fmt.Errorf("member %q: %w", pl.MemberID, err)
			}
			mr.notBefore = append(mr.notBefore, off)
			e := md.Estimate(pl.MemberID, t.TypeKey)
			mr.samplers = append(mr.samplers, newSampler(e, md.params, factor))
			mr.hours = append(mr.hours, make([]float64, runs))
			mr.days = append(mr.days, make([]int, runs))
		}
		mrs = append(mrs, mr)
	}
	return mrs, nil
}

// notBeforeDay is the task's NotBefore as a day index from the calendar
// start: 0 when unset or not later than the start.
func notBeforeDay(calStart time.Time, t Task) (int, error) {
	if t.NotBefore.IsZero() {
		return 0, nil
	}
	off := int(math.Round(dateOf(t.NotBefore).Sub(dateOf(calStart)).Hours() / 24))
	if off >= MaxHorizonDays {
		return 0, fmt.Errorf("%w: task %q starts beyond the horizon", ErrInvalidInput, t.ID)
	}
	return max(off, 0), nil
}

func (md *Model) sigmaFactor(s StateLink) float64 {
	if s == StateWidened {
		return md.params.StateSigmaFactor
	}
	return 1
}

// runOnce draws run s for every member, tasks in queue order.
func runOnce(mrs []*memberRun, s int, r *rand.Rand) error {
	for _, mr := range mrs {
		if len(mr.plan.Tasks) == 0 {
			continue
		}
		walk := newCalWalk(mr.base, mr.plan.Calendar.UnplannedRatios, r)
		for j, t := range mr.plan.Tasks {
			if err := walk.waitUntil(mr.notBefore[j], r); err != nil {
				return fmt.Errorf("member %q: %w", mr.plan.MemberID, err)
			}
			h := t.EstimateHours * math.Exp(mr.samplers[j].draw(r))
			d, err := walk.consume(h, r)
			if err != nil {
				return fmt.Errorf("member %q: %w", mr.plan.MemberID, err)
			}
			mr.hours[j][s], mr.days[j][s] = h, d
		}
	}
	return nil
}

func (md *Model) summarize(mr *memberRun, seed uint64, runs int) MemberForecast {
	start := dateOf(mr.plan.Calendar.Start)
	mf := MemberForecast{MemberID: mr.plan.MemberID}
	for j, t := range mr.plan.Tasks {
		sm := mr.samplers[j]
		days := mr.days[j]
		tf := TaskForecast{
			TaskID:   t.ID,
			TypeKey:  t.TypeKey,
			Estimate: sm.est,
			Hours:    hourQuantiles(mr.hours[j]),
			P50Date:  start.AddDate(0, 0, dayQuantile(days, 0.5)),
			P90Date:  start.AddDate(0, 0, dayQuantile(days, 0.9)),
			Detail:   md.detail(sm, mr.plan.State, seed, runs),
		}
		mf.Tasks = append(mf.Tasks, tf)
	}
	if n := len(mf.Tasks); n > 0 {
		mf.P50Date, mf.P90Date = mf.Tasks[n-1].P50Date, mf.Tasks[n-1].P90Date
	}
	return mf
}

func (md *Model) detail(sm sampler, state StateLink, seed uint64, runs int) ModelDetail {
	e := sm.est
	if state == "" {
		state = StateNone
	}
	return ModelDetail{
		NPK: e.NPK, CountPK: e.CountPK, NP: e.NP, NK: e.NK,
		Mu0: e.Mu0, Mu: e.Mu, Sigma: e.Sigma, Tau: e.Tau, Sigma0: e.Sigma0,
		Kappa: md.params.Kappa, KappaT: md.params.KappaT, KappaP: md.params.KappaP,
		Basis: e.Basis, LowHistory: e.LowHistory, EBS: sm.lambda > 0,
		StateLink: state, SigmaFactor: sm.factor, Seed: seed, Runs: runs,
	}
}

// earliestStart anchors team dates. [추정] Plans normally share one start;
// if not, each member's day index is shifted onto the earliest start.
func earliestStart(mrs []*memberRun) time.Time {
	anchor := dateOf(mrs[0].plan.Calendar.Start)
	for _, mr := range mrs[1:] {
		if d := dateOf(mr.plan.Calendar.Start); d.Before(anchor) {
			anchor = d
		}
	}
	return anchor
}

// teamDays is, per run, the latest member's last finish day measured from
// earliestStart; nil when no member has tasks.
func teamDays(mrs []*memberRun) []int {
	if len(mrs) == 0 {
		return nil
	}
	var team []int
	anchor := earliestStart(mrs)
	for _, mr := range mrs {
		n := len(mr.days)
		if n == 0 {
			continue
		}
		off := int(math.Round(dateOf(mr.plan.Calendar.Start).Sub(anchor).Hours() / 24))
		last := mr.days[n-1]
		if team == nil {
			team = make([]int, len(last))
		}
		for s, d := range last {
			team[s] = max(team[s], d+off)
		}
	}
	return team
}

// hourQuantiles uses linear interpolation between order statistics.
func hourQuantiles(xs []float64) Quantiles {
	s := slices.Clone(xs)
	sort.Float64s(s)
	return Quantiles{
		P05: interp(s, 0.05), P25: interp(s, 0.25), P50: interp(s, 0.5),
		P75: interp(s, 0.75), P95: interp(s, 0.95),
	}
}

func interp(sorted []float64, q float64) float64 {
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := min(lo+1, len(sorted)-1)
	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

// dayQuantile uses the nearest-rank rule. [추정] Days are whole calendar
// days, so interpolating would invent half days; nearest rank keeps "by this
// day in q of runs" literally true.
func dayQuantile(days []int, q float64) int {
	s := slices.Clone(days)
	slices.Sort(s)
	k := int(math.Ceil(q*float64(len(s)))) - 1
	return s[max(k, 0)]
}
