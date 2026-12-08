package rehearse

import (
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
)

// D1 constants (적중률 보정).
const (
	// MinSample: 10건 미만은 "아직 판단하기 일러요".
	MinSample = 10
	// TrendWindow: 내 예측 적중률은 앞 10건 대비 뒤 10건.
	TrendWindow = 10
	// MissStreak: 에이전트 1순위가 연속 3회 빗나간 팀원은 연습 화면에 알린다(보정 행동 2).
	// 면담 준비 우선순위 보정(persona.MissedAxes)과 같은 값.
	MissStreak = persona.MissStreak
)

// Prediction hit values ('부분'은 0.5).
const (
	HitYes     = 1.0
	HitPartial = 0.5
	HitNo      = 0.0
)

// Rates are the four D1 values with the sample count. Nil = no outcome yet.
type Rates struct {
	N        int      `json:"n"`
	Early    bool     `json:"early"` // N < MinSample
	MyHit    *float64 `json:"myHit"`
	AgentTop *float64 `json:"agentTop"`
	Coverage *float64 `json:"coverage"`
	Chance   *float64 `json:"chance"`
	// Trend is my hit rate of the first and the last TrendWindow outcomes
	// (only when they do not overlap, N ≥ 2·TrendWindow).
	Trend *Trend `json:"trend"`
}

// Trend compares the first and last windows of my predictions.
type Trend struct {
	First float64 `json:"first"`
	Last  float64 `json:"last"`
}

// Accuracy computes D1 over outcomes in the order they were recorded.
func Accuracy(outs []store.RehearsalOutcome) Rates {
	r := Rates{N: len(outs), Early: len(outs) < MinSample}
	if len(outs) == 0 {
		return r
	}
	var my, top, cover, chance float64
	for _, o := range outs {
		my += o.Hit
		if o.ActualRank != nil {
			cover++
			if *o.ActualRank == 1 {
				top++
			}
		}
		if o.BranchCount > 0 {
			chance += 1 / float64(o.BranchCount)
		}
	}
	n := float64(len(outs))
	r.MyHit, r.AgentTop, r.Coverage, r.Chance = ratio(my, n), ratio(top, n), ratio(cover, n), ratio(chance, n)
	if len(outs) >= 2*TrendWindow {
		r.Trend = &Trend{First: meanHit(outs[:TrendWindow]), Last: meanHit(outs[len(outs)-TrendWindow:])}
	}
	return r
}

func ratio(x, n float64) *float64 {
	v := x / n
	return &v
}

func meanHit(outs []store.RehearsalOutcome) float64 {
	var s float64
	for _, o := range outs {
		s += o.Hit
	}
	return s / float64(len(outs))
}

// TopMissStreak: the member's last MissStreak outcomes all missed rank 1.
func TopMissStreak(outs []store.RehearsalOutcome) bool {
	if len(outs) < MissStreak {
		return false
	}
	for _, o := range outs[len(outs)-MissStreak:] {
		if o.ActualRank != nil && *o.ActualRank == 1 {
			return false
		}
	}
	return true
}

// ByMember groups outcomes per member, keeping their order.
func ByMember(outs []store.RehearsalOutcome) map[string][]store.RehearsalOutcome {
	m := map[string][]store.RehearsalOutcome{}
	for _, o := range outs {
		m[o.MemberID] = append(m[o.MemberID], o)
	}
	return m
}
