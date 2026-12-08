package forecast

import "math"

// Basis says how much an estimate leans on the member's own history.
type Basis string

const (
	// BasisOwnType: the member has history for this work type.
	BasisOwnType Basis = "own_type"
	// BasisOwnOverall: none for this type, but the member has other history.
	BasisOwnOverall Basis = "own_overall"
	// BasisTeam: the member has no history — "팀 평균으로 시작".
	BasisTeam Basis = "team"
	// BasisDefault: the team has no history either; μ = ln 1.35.
	BasisDefault Basis = "default"
)

// Estimate is the per (member, type) log-ratio distribution.
// N* fields are effective sample sizes n = Σω.
type Estimate struct {
	MemberID string
	TypeKey  string
	NPK      float64 // effective n for this member and type
	CountPK  int     // raw count for this member and type
	NP       float64 // effective n for this member, all types
	NK       float64 // effective n for this type, whole team
	Mu0      float64
	Mu       float64
	Sigma    float64
	Tau      float64
	Sigma0   float64
	Basis    Basis
	// LowHistory: n_pk < 6, so the UI must add "이 종류 이력 n건 — 개인
	// 전체·팀 이력에 많이 기댐".
	LowHistory bool

	resid []float64 // x_j − x̄_pk for empirical resampling
	cumW  []float64 // cumulative ω over resid
}

// StartsFromTeamAverage is true when the member has no history at all, so
// the UI shows "팀 평균으로 시작" (검증).
func (e Estimate) StartsFromTeamAverage() bool {
	return e.Basis == BasisTeam || e.Basis == BasisDefault
}

// Estimate returns the posterior for member p and type k.
func (md *Model) Estimate(member, typ string) Estimate {
	p := md.params
	e := Estimate{MemberID: member, TypeKey: typ, Sigma0: md.sigma0}
	if s := md.byMember[member]; s != nil {
		e.NP = s.w
	}
	if s := md.byType[typ]; s != nil {
		e.NK = s.w
	}
	e.Mu0 = md.mu0(member, typ)
	e.Basis = md.basis(member, typ)
	c := md.cells[cellKey{member, typ}]
	if c == nil {
		// Cold start: μ = μ0, σ = 0.6 regardless of team σ0.
		e.Mu = e.Mu0
		e.Sigma = p.ColdStartSigma
		e.Tau = math.Sqrt(e.Sigma * e.Sigma / p.Kappa)
		e.LowHistory = true
		return e
	}
	n, mean := c.w, c.mean()
	e.NPK, e.CountPK = n, c.count
	e.Mu = shrink(n, mean, p.Kappa, e.Mu0)
	s2 := weightedVar(c.xs, c.ws, mean)
	sigma2 := shrink(n, s2, p.Kappa, md.sigma0*md.sigma0)
	e.Sigma = math.Sqrt(sigma2)
	e.Tau = math.Sqrt(sigma2 / (n + p.Kappa))
	e.LowHistory = n < p.EBSMinN
	e.resid, e.cumW = residuals(c.xs, c.ws, mean)
	return e
}

func (md *Model) basis(member, typ string) Basis {
	switch {
	case md.cells[cellKey{member, typ}] != nil:
		return BasisOwnType
	case md.byMember[member] != nil:
		return BasisOwnOverall
	case md.team.count > 0:
		return BasisTeam
	default:
		return BasisDefault
	}
}

// weightedVar is s²_pk. [추정] does not say biased or unbiased; the
// plain Σω(x−x̄)²/Σω runs low for the small cells this tool lives with
// (synthetic 90% coverage sat near 87%), so the reliability-weight correction
// V1²/(V1²−V2) is applied. A single item gives 0 and leans on σ0 via κ.
func weightedVar(xs, ws []float64, mean float64) float64 {
	var ss, v1, v2 float64
	for i, x := range xs {
		d := x - mean
		ss += ws[i] * d * d
		v1 += ws[i]
		v2 += ws[i] * ws[i]
	}
	if v1*v1-v2 <= 0 {
		return 0
	}
	return ss * v1 / (v1*v1 - v2)
}

func residuals(xs, ws []float64, mean float64) (resid, cum []float64) {
	resid = make([]float64, len(xs))
	cum = make([]float64, len(xs))
	var acc float64
	for i, x := range xs {
		resid[i] = x - mean
		acc += ws[i]
		cum[i] = acc
	}
	return resid, cum
}
