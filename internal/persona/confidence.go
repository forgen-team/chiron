// Package persona holds chiron's rule-based reasoning about a teammate: the
// evidence-grade confidence of hypotheses. Everything here is a
// pure function of its inputs — no storage, no clock, no LLM self-rating.
package persona

import (
	"math"
	"strings"
	"time"
)

// Grade is the evidence grade (table).
type Grade string

const (
	G1 Grade = "G1" // 행동 관찰
	G2 Grade = "G2" // 과거 사례(말)
	G3 Grade = "G3" // 가상 상황 선택(말)
	G4 Grade = "G4" // 선호(말)
	G5 Grade = "G5" // 전언
)

// Grades lists every grade in order.
var Grades = []Grade{G1, G2, G3, G4, G5}

// Mode is whether the evidence is something the teammate said or did.
type Mode string

const (
	Said Mode = "said"
	Did  Mode = "did"
)

// Stance is how a piece of evidence relates to a hypothesis.
type Stance string

const (
	Support    Stance = "support"
	Contradict Stance = "contradict"
)

// Level is the confidence shown on screen as one of five words (모름/낮음/중간/높음/충돌).
type Level string

const (
	Unknown  Level = "unknown"
	Low      Level = "low"
	Medium   Level = "medium"
	High     Level = "high"
	Conflict Level = "conflict"
)

// rank orders the non-conflict levels for the axis roll-up.
var rank = map[Level]int{Unknown: 0, Low: 1, Medium: 2, High: 3}

// Params are the tunable numbers. All defaults are [제안값] to be
// adjusted in the first trial (O12: fixed + hidden advanced setting).
type Params struct {
	GradeWeights map[Grade]float64
	// HalfLifeDays: r(e) = 0.5^(age/HalfLifeDays).
	HalfLifeDays float64
	// MaxAgeDays: evidence older than this is left out (not deleted).
	MaxAgeDays float64
	// UnconditionedFactor: an unconditioned piece of evidence counts this much as
	// support of a conditional hypothesis.
	UnconditionedFactor float64
	// Conflict when S⁻ ≥ ConflictMin and S⁻ ≥ ConflictRatio·S⁺.
	ConflictMin   float64
	ConflictRatio float64
	// Unknown below UnknownBelow, low below LowBelow (or fewer than MinOccasions
	// days), medium below MediumBelow (or no did evidence).
	UnknownBelow float64
	LowBelow     float64
	MediumBelow  float64
	MinOccasions int
}

// Defaults (all [제안값]).
const (
	DefaultHalfLifeDays        = 180.0 // 최근성: 반감기 180일
	DefaultMaxAgeDays          = 365.0 // 최근성: 365일 넘은 근거는 계산에서 뺀다
	DefaultUnconditionedFactor = 0.5   // 조건부 가설: 조건 없는 근거는 support 로 0.5배
	DefaultConflictMin         = 0.5   // 확신도 표 '충돌': S⁻ ≥ 0.5
	DefaultConflictRatio       = 0.4   // 확신도 표 '충돌': S⁻ ≥ 0.4·S⁺
	DefaultUnknownBelow        = 0.5   // 확신도 표 '모름': S⁺ < 0.5
	DefaultLowBelow            = 1.5   // 확신도 표 '낮음': S⁺ < 1.5
	DefaultMediumBelow         = 3.0   // 확신도 표 '중간': S⁺ < 3.0
	DefaultMinOccasions        = 2     // 확신도 표 '낮음': occasions < 2
)

// DefaultGradeWeights is w_g of the grade table.
func DefaultGradeWeights() map[Grade]float64 {
	return map[Grade]float64{G1: 1.0, G2: 0.7, G3: 0.5, G4: 0.5, G5: 0.3}
}

// DefaultParams returns the defaults.
func DefaultParams() Params {
	return Params{
		GradeWeights:        DefaultGradeWeights(),
		HalfLifeDays:        DefaultHalfLifeDays,
		MaxAgeDays:          DefaultMaxAgeDays,
		UnconditionedFactor: DefaultUnconditionedFactor,
		ConflictMin:         DefaultConflictMin,
		ConflictRatio:       DefaultConflictRatio,
		UnknownBelow:        DefaultUnknownBelow,
		LowBelow:            DefaultLowBelow,
		MediumBelow:         DefaultMediumBelow,
		MinOccasions:        DefaultMinOccasions,
	}
}

// WithGradeWeights returns a copy with some grade weights replaced (the
// axis_weights overrides, e.g. {"G4": 0.8} for the channel axis).
func (p Params) WithGradeWeights(overrides map[Grade]float64) Params {
	merged := make(map[Grade]float64, len(p.GradeWeights)+len(overrides))
	for g, w := range p.GradeWeights {
		merged[g] = w
	}
	for g, w := range overrides {
		merged[g] = w
	}
	p.GradeWeights = merged
	return p
}

// Evidence is one approved piece of evidence as the calculation needs it.
type Evidence struct {
	ID         string
	Grade      Grade
	Mode       Mode
	ObservedAt time.Time
	// Situation is the evidence's if-condition ("" = unconditioned).
	Situation string
	// Excluded: the user marked it as wrongly extracted — it never counts.
	Excluded bool
}

// Link ties evidence to a hypothesis with a stance.
type Link struct {
	Evidence Evidence
	Stance   Stance
}

// Result is a hypothesis' confidence and the counts behind it. Support and
// Contra (S⁺, S⁻) are kept for the cache and tests; screens show only Level
// and the counts (no score on screen).
type Result struct {
	Level Level
	// SaidDidConflict names a conflict "말-행동 충돌": support and contradict
	// evidence include different modes.
	SaidDidConflict bool
	Support         float64
	Contra          float64
	SupportN        int
	ContraN         int
	// Occasions is the number of distinct days (UTC date of observed_at) with support.
	Occasions int
	HasDid    bool
	// SaidN and DidN count the evidence that counted (support and contradict).
	SaidN    int
	DidN     int
	NewestAt time.Time
}

// Recency is r(e) = 0.5^(ageDays/halfLife); future dates count as today.
func Recency(ageDays, halfLifeDays float64) float64 {
	if ageDays < 0 {
		ageDays = 0
	}
	return math.Pow(0.5, ageDays/halfLifeDays)
}

// SameSituation compares situation tags (trimmed, case-insensitive).
func SameSituation(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// situationFactor is how much a linked piece of evidence counts for a
// hypothesis with the given situation (조건부 가설): a general hypothesis
// counts everything; a conditional one counts the same situation fully and,
// for support only, unconditioned evidence at UnconditionedFactor.
func situationFactor(hypSituation string, link Link, p Params) float64 {
	if strings.TrimSpace(hypSituation) == "" {
		return 1
	}
	if SameSituation(hypSituation, link.Evidence.Situation) {
		return 1
	}
	if strings.TrimSpace(link.Evidence.Situation) == "" && link.Stance == Support {
		return p.UnconditionedFactor
	}
	return 0
}

// weight is w_g(e) · r(e) · situation factor, or 0 when the evidence does not count.
func weight(hypSituation string, link Link, now time.Time, p Params) float64 {
	e := link.Evidence
	if e.Excluded {
		return 0
	}
	age := now.Sub(e.ObservedAt).Hours() / 24
	if age > p.MaxAgeDays {
		return 0
	}
	return p.GradeWeights[e.Grade] * Recency(age, p.HalfLifeDays) * situationFactor(hypSituation, link, p)
}

// Confidence computes a hypothesis' confidence from its linked evidence.
func Confidence(hypSituation string, links []Link, now time.Time, p Params) Result {
	var res Result
	days := map[string]bool{}
	var supportModes, contraModes [2]bool // [said, did]
	for _, link := range links {
		w := weight(hypSituation, link, now, p)
		if w <= 0 {
			continue
		}
		e := link.Evidence
		modes := &contraModes
		if link.Stance == Support {
			res.Support += w
			res.SupportN++
			days[e.ObservedAt.UTC().Format("2006-01-02")] = true
			res.HasDid = res.HasDid || e.Mode == Did
			modes = &supportModes
		} else {
			res.Contra += w
			res.ContraN++
		}
		if e.Mode == Did {
			res.DidN++
			modes[1] = true
		} else {
			res.SaidN++
			modes[0] = true
		}
		if e.ObservedAt.After(res.NewestAt) {
			res.NewestAt = e.ObservedAt
		}
	}
	res.Occasions = len(days)
	res.Level = level(res, p)
	if res.Level == Conflict {
		res.SaidDidConflict = (supportModes[0] && contraModes[1]) || (supportModes[1] && contraModes[0])
	}
	return res
}

// epsilon absorbs float sums landing a hair off a threshold (0.7+0.8 vs 1.5):
// a sum that equals a threshold on paper is treated as equal.
const epsilon = 1e-9

func atLeast(a, b float64) bool { return a >= b-epsilon }
func below(a, b float64) bool   { return a < b-epsilon }

// level applies the table top to bottom.
func level(r Result, p Params) Level {
	switch {
	case atLeast(r.Contra, p.ConflictMin) && atLeast(r.Contra, p.ConflictRatio*r.Support):
		return Conflict
	case below(r.Support, p.UnknownBelow):
		return Unknown
	case below(r.Support, p.LowBelow) || r.Occasions < p.MinOccasions:
		return Low
	case below(r.Support, p.MediumBelow) || !r.HasDid:
		return Medium
	default:
		return High
	}
}

// AxisLevel rolls an axis' active hypotheses up: any conflict makes the
// axis a conflict, otherwise the highest level; no hypothesis is unknown.
func AxisLevel(levels []Level) Level {
	best := Unknown
	for _, l := range levels {
		if l == Conflict {
			return Conflict
		}
		if rank[l] > rank[best] {
			best = l
		}
	}
	return best
}
