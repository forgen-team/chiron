// Package forecast is the work-allocation engine: per work
// type speed from each member's own history, partially pooled toward the team
// (κ), and a calendar Monte Carlo that turns it into 50%/90% finish dates.
//
// The package is pure: no storage, no clock, no global randomness. Callers
// pass observations, calendars and a seed; the same inputs and seed give the
// same result. Output is a range per member and per task. There is no
// ranking, score or "best person" API on purpose (guardrails): callers
// must not sort or compare members by these numbers.
package forecast

import (
	"errors"
	"fmt"
	"math"
)

// [제안값] defaults (adjustable later through hidden advanced
// settings).
const (
	DefaultKappa             = 3.0  // κ: (p,k) cell shrinkage toward μ0
	DefaultKappaT            = 5.0  // κ_T: type mean shrinkage toward team mean
	DefaultKappaP            = 5.0  // κ_P: member mean shrinkage toward team mean
	DefaultHistoryWindowDays = 180  // history window (Spolsky 6 months)
	DefaultHalfLifeDays      = 90.0 // time weight ω = 0.5^(age/90)
	DefaultRuns              = 2000 // Monte Carlo runs per simulation
	DefaultEBSMinN           = 6.0  // n_pk ≥ 6 enables empirical resampling
	DefaultMinTeamForSigma0  = 10   // fewer team points → σ0 = 0.6
	DefaultStateSigmaFactor  = 1.3  // state link widens σ only, μ fixed
	DefaultColdStartSigma    = 0.6  // σ for cold start and σ0 fallback
	DefaultUnplannedDays     = 90   // window for unplanned interruption ratios
)

// DefaultColdStartRatio is the starting actual/estimate ratio when nothing is
// known: "평균 공수 초과 30~40%" ([조사 f-2]).
const DefaultColdStartRatio = 1.35

// DefaultOutlierRatio: |ln(actual/estimate)| > ln 8 is left out of the fit and
// reported as "확인 필요".
const DefaultOutlierRatio = 8.0

// MaxHorizonDays caps the calendar walk. [추정] 10 years: far beyond any real
// allocation, it only stops an endless walk when a calendar has no capacity
// (e.g. every day is leave) and turns it into ErrNoCapacity.
const MaxHorizonDays = 3650

// ErrInvalidInput marks bad parameters or inputs; wrapped errors say which.
var ErrInvalidInput = errors.New("forecast: invalid input")

// ErrNoCapacity means a member's calendar never frees enough focus time to
// finish the queued work within MaxHorizonDays.
var ErrNoCapacity = errors.New("forecast: no capacity within horizon")

// Params are the model knobs. Use DefaultParams and override fields.
type Params struct {
	Kappa, KappaT, KappaP float64
	HistoryWindowDays     int
	HalfLifeDays          float64
	OutlierLogRatio       float64 // compare against |x|
	ColdStartMu           float64 // ln of DefaultColdStartRatio
	ColdStartSigma        float64
	MinTeamForSigma0      int
	EBSMinN               float64
	Runs                  int
	StateSigmaFactor      float64
}

// DefaultParams returns the [제안값] set.
func DefaultParams() Params {
	return Params{
		Kappa:             DefaultKappa,
		KappaT:            DefaultKappaT,
		KappaP:            DefaultKappaP,
		HistoryWindowDays: DefaultHistoryWindowDays,
		HalfLifeDays:      DefaultHalfLifeDays,
		OutlierLogRatio:   math.Log(DefaultOutlierRatio),
		ColdStartMu:       math.Log(DefaultColdStartRatio),
		ColdStartSigma:    DefaultColdStartSigma,
		MinTeamForSigma0:  DefaultMinTeamForSigma0,
		EBSMinN:           DefaultEBSMinN,
		Runs:              DefaultRuns,
		StateSigmaFactor:  DefaultStateSigmaFactor,
	}
}

// Validate reports the first out-of-range field.
func (p Params) Validate() error {
	switch {
	case p.Kappa <= 0 || p.KappaT <= 0 || p.KappaP <= 0:
		return fmt.Errorf("%w: kappa values must be > 0", ErrInvalidInput)
	case p.HistoryWindowDays <= 0 || p.HalfLifeDays <= 0:
		return fmt.Errorf("%w: history window and half-life must be > 0", ErrInvalidInput)
	case p.OutlierLogRatio <= 0 || p.ColdStartSigma <= 0:
		return fmt.Errorf("%w: outlier ratio and cold-start sigma must be > 0", ErrInvalidInput)
	case p.Runs <= 0:
		return fmt.Errorf("%w: runs must be > 0", ErrInvalidInput)
	case p.StateSigmaFactor < 1:
		return fmt.Errorf("%w: state sigma factor must be ≥ 1 (it only widens)", ErrInvalidInput)
	case math.IsNaN(p.ColdStartMu) || math.IsInf(p.ColdStartMu, 0):
		return fmt.Errorf("%w: cold-start mu must be finite", ErrInvalidInput)
	}
	return nil
}
