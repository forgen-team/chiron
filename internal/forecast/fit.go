package forecast

import (
	"fmt"
	"math"
	"time"
)

// Observation is one finished work item (work_items with status done).
// ActualHours is focus time with work_interruptions already taken out.
type Observation struct {
	ID            string
	MemberID      string
	TypeKey       string
	EstimateHours float64
	ActualHours   float64
	FinishedAt    time.Time
}

// ExcludeReason says why an observation was left out of the fit.
type ExcludeReason string

const (
	// ExcludeOutlier: |ln(actual/estimate)| > ln 8 — shown as "확인 필요".
	ExcludeOutlier ExcludeReason = "outlier"
	// ExcludeInvalid: non-positive hours make the log ratio undefined.
	ExcludeInvalid ExcludeReason = "invalid"
)

// Excluded is an observation left out of the fit, so the UI can ask the user
// to check it instead of silently dropping it.
type Excluded struct {
	ID       string
	Reason   ExcludeReason
	LogRatio float64 // 0 when Reason is ExcludeInvalid
}

// wsum is a weighted running sum.
type wsum struct {
	w, wx float64
	count int
}

func (s *wsum) add(x, w float64) {
	s.w += w
	s.wx += w * x
	s.count++
}

func (s wsum) mean() float64 {
	if s.w == 0 {
		return 0
	}
	return s.wx / s.w
}

type cellKey struct{ member, typ string }

type cell struct {
	wsum
	xs, ws []float64
}

// Model is a fitted hierarchy. It is read-only after Fit and safe for
// concurrent Estimate calls.
type Model struct {
	params   Params
	team     wsum
	byType   map[string]*wsum
	byMember map[string]*wsum
	cells    map[cellKey]*cell
	order    []cellKey // insertion order keeps float sums reproducible
	m        float64   // team mean
	sigma0   float64
	excluded []Excluded
}

// Fit builds the model from finished work as of now.
func Fit(obs []Observation, now time.Time, p Params) (*Model, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	md := &Model{
		params:   p,
		byType:   map[string]*wsum{},
		byMember: map[string]*wsum{},
		cells:    map[cellKey]*cell{},
	}
	for _, o := range obs {
		if o.MemberID == "" || o.TypeKey == "" {
			return nil, fmt.Errorf("%w: observation %q needs member and type", ErrInvalidInput, o.ID)
		}
		md.addObservation(o, now)
	}
	md.m = p.ColdStartMu
	if md.team.count > 0 {
		md.m = md.team.mean()
	}
	md.sigma0 = md.teamSigma0()
	return md, nil
}

func (md *Model) addObservation(o Observation, now time.Time) {
	p := md.params
	age := now.Sub(o.FinishedAt).Hours() / 24
	if age < 0 {
		age = 0 // [추정] finished "in the future" means clock skew; treat as today.
	}
	if age > float64(p.HistoryWindowDays) {
		return
	}
	if !(o.EstimateHours > 0) || !(o.ActualHours > 0) {
		md.excluded = append(md.excluded, Excluded{ID: o.ID, Reason: ExcludeInvalid})
		return
	}
	x := math.Log(o.ActualHours / o.EstimateHours)
	if math.Abs(x) > p.OutlierLogRatio {
		md.excluded = append(md.excluded, Excluded{ID: o.ID, Reason: ExcludeOutlier, LogRatio: x})
		return
	}
	w := math.Pow(0.5, age/p.HalfLifeDays)
	md.team.add(x, w)
	getSum(md.byType, o.TypeKey).add(x, w)
	getSum(md.byMember, o.MemberID).add(x, w)
	k := cellKey{o.MemberID, o.TypeKey}
	c := md.cells[k]
	if c == nil {
		c = &cell{}
		md.cells[k] = c
		md.order = append(md.order, k)
	}
	c.add(x, w)
	c.xs = append(c.xs, x)
	c.ws = append(c.ws, w)
}

func getSum(m map[string]*wsum, key string) *wsum {
	s := m[key]
	if s == nil {
		s = &wsum{}
		m[key] = s
	}
	return s
}

// Excluded lists observations inside the window that the fit left out.
func (md *Model) Excluded() []Excluded {
	return append([]Excluded(nil), md.excluded...)
}

// Sigma0 is the team residual standard deviation used as the σ prior.
func (md *Model) Sigma0() float64 { return md.sigma0 }

// TeamMean is m, the weighted team mean of the log ratio.
func (md *Model) TeamMean() float64 { return md.m }

// shrink is (n·x̄ + κ·prior)/(n + κ).
func shrink(n, mean, kappa, prior float64) float64 {
	return (n*mean + kappa*prior) / (n + kappa)
}

func (md *Model) typeMean(typ string) float64 {
	s := md.byType[typ]
	if s == nil {
		return md.m
	}
	return shrink(s.w, s.mean(), md.params.KappaT, md.m)
}

func (md *Model) memberMean(member string) float64 {
	s := md.byMember[member]
	if s == nil {
		return md.m
	}
	return shrink(s.w, s.mean(), md.params.KappaP, md.m)
}

// mu0 is the (p,k) prior: member bias plus type bias.
func (md *Model) mu0(member, typ string) float64 {
	return md.memberMean(member) + (md.typeMean(typ) - md.m)
}

// teamSigma0: says "팀 전체 잔차 분산". [추정] The residual of each point
// is taken against its own cell prior μ0 (additive member+type model), so σ0
// covers what the hierarchy cannot explain; between-cell spread left over by
// shrinkage makes it slightly wide, which errs toward honest 90% ranges.
func (md *Model) teamSigma0() float64 {
	if md.team.count < md.params.MinTeamForSigma0 {
		return md.params.ColdStartSigma
	}
	var ss, sw float64
	for _, k := range md.order {
		c := md.cells[k]
		prior := md.mu0(k.member, k.typ)
		for i, x := range c.xs {
			d := x - prior
			ss += c.ws[i] * d * d
			sw += c.ws[i]
		}
	}
	return math.Sqrt(ss / sw)
}
