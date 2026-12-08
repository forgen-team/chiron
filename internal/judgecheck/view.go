package judgecheck

import (
	"sort"

	"github.com/forgen-team/chiron/internal/store"
)

// Outcomes of one judgment in a check (화면 글자: 어긋남 · 뒷받침 · 근거 없음).
const (
	OutcomeContradicted = "contradicted" // 어긋나는 인용이 하나라도 있음(뒷받침도 함께 보일 수 있음)
	OutcomeSupported    = "supported"
	OutcomeNoBasis      = "no_basis"
)

// outcomeOrder puts 어긋남 first (화면은 어긋남을 먼저), then 뒷받침, then 근거 없음.
var outcomeOrder = map[string]int{OutcomeContradicted: 0, OutcomeSupported: 1, OutcomeNoBasis: 2}

// JudgmentInfo is the judgment as it is now (statement, current confidence).
type JudgmentInfo struct {
	ID           string  `json:"id"`
	AxisKey      string  `json:"axisKey"`
	AxisLabel    string  `json:"axisLabel"`
	Statement    string  `json:"statement"`
	Situation    *string `json:"situation"`
	Confidence   string  `json:"confidence"`
	SupportCount int     `json:"supportCount"`
	ContraCount  int     `json:"contraCount"`
	Retired      bool    `json:"retired"`
}

// JudgmentResult is one judgment of a check with its findings (어긋남 first).
type JudgmentResult struct {
	Judgment JudgmentInfo         `json:"judgment"`
	Outcome  string               `json:"outcome"`
	Findings []store.JudgeFinding `json:"findings"`
}

// CheckView is a stored check as the screen shows it.
type CheckView struct {
	ID        string           `json:"id"`
	CreatedAt string           `json:"createdAt"`
	State     string           `json:"state"`
	Scope     store.JudgeScope `json:"scope"`
	Notes     store.JudgeNotes `json:"notes"`
	Results   []JudgmentResult `json:"results"`
}

// View groups a check's findings by judgment and orders them: judgments with
// a contradicting quote first, then supported, then no basis (stable within
// a group, in the order the judgments were checked); inside a judgment the
// contradicting quotes come first. Judgments no longer known are skipped.
func View(c store.JudgeCheck, infos map[string]JudgmentInfo) CheckView {
	v := CheckView{ID: c.ID, CreatedAt: c.CreatedAt, State: c.State, Scope: c.Scope, Notes: c.Notes, Results: []JudgmentResult{}}
	for _, id := range c.HypothesisIDs {
		info, ok := infos[id]
		if !ok {
			continue
		}
		r := JudgmentResult{Judgment: info, Findings: []store.JudgeFinding{}}
		for _, f := range c.Findings {
			if f.HypothesisID == id {
				r.Findings = append(r.Findings, f)
			}
		}
		sort.SliceStable(r.Findings, func(i, j int) bool {
			return r.Findings[i].Verdict == VerdictContradicts && r.Findings[j].Verdict != VerdictContradicts
		})
		r.Outcome = outcomeOf(r.Findings)
		v.Results = append(v.Results, r)
	}
	sort.SliceStable(v.Results, func(i, j int) bool {
		return outcomeOrder[v.Results[i].Outcome] < outcomeOrder[v.Results[j].Outcome]
	})
	return v
}

func outcomeOf(fs []store.JudgeFinding) string {
	if len(fs) == 0 {
		return OutcomeNoBasis
	}
	if fs[0].Verdict == VerdictContradicts {
		return OutcomeContradicted
	}
	return OutcomeSupported
}

// Infos indexes the member's judgments (active and retired) for View.
func Infos(axes []store.AxisView) map[string]JudgmentInfo {
	out := map[string]JudgmentInfo{}
	for _, a := range axes {
		for _, h := range a.Hypotheses {
			out[h.ID] = JudgmentInfo{ID: h.ID, AxisKey: a.Key, AxisLabel: a.Label, Statement: h.Statement, Situation: h.Situation,
				Confidence: string(h.Confidence), SupportCount: h.SupportCount, ContraCount: h.ContraCount}
		}
		for _, h := range a.Retired {
			out[h.ID] = JudgmentInfo{ID: h.ID, AxisKey: a.Key, AxisLabel: a.Label, Statement: h.Statement, Situation: h.Situation,
				Confidence: "unknown", Retired: true}
		}
	}
	return out
}
