package forecast

import (
	"math"
	"math/rand/v2"
	"sort"
)

// sampler draws the log ratio x for one (member, type):
// with n_pk ≥ 6, empirical resampling (EBS) with probability λ = n/(n+κ),
// otherwise Normal(μ, σ² + τ²).
type sampler struct {
	est    Estimate
	sd     float64 // factor × √(σ² + τ²)
	lambda float64 // 0 disables EBS
	factor float64 // state link widening; μ is never moved
}

func newSampler(e Estimate, p Params, factor float64) sampler {
	s := sampler{
		est:    e,
		sd:     factor * math.Sqrt(e.Sigma*e.Sigma+e.Tau*e.Tau),
		factor: factor,
	}
	// [추정] n_pk is the effective n = Σω, as every other n; a cell
	// of six old items (ω ≈ 0.3 each) therefore stays on the wide normal.
	if e.NPK >= p.EBSMinN && len(e.resid) > 0 {
		s.lambda = e.NPK / (e.NPK + p.Kappa)
	}
	return s
}

func (s sampler) draw(r *rand.Rand) float64 {
	if s.lambda > 0 && r.Float64() < s.lambda {
		// [추정] The state link scales the resampled residual too, so the
		// whole draw widens around μ, not only the normal branch.
		return s.est.Mu + s.factor*s.pickResidual(r)
	}
	return s.est.Mu + s.sd*r.NormFloat64()
}

// pickResidual draws x_j − x̄_pk with probability ∝ ω_j.
func (s sampler) pickResidual(r *rand.Rand) float64 {
	cum := s.est.cumW
	u := r.Float64() * cum[len(cum)-1]
	i := sort.SearchFloat64s(cum, u)
	if i >= len(cum) {
		i = len(cum) - 1
	}
	return s.est.resid[i]
}
