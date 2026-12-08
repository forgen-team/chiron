// Package rehearse runs the rehearsal flow: the persona injection built
// from approved evidence only, branch
// generation after the owner's locked prediction, speaking practice, feedback,
// the actual result with its G1 evidence candidates, and the D1 numbers.
// Every model call goes through the single send entry point (internal/aisend).
package rehearse

import (
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
)

// MaxQuotesPerHypothesis [제안값 주입 구조 "인용: 「…」「…」"]: 가설당 인용 수(최근 것부터).
const MaxQuotesPerHypothesis = 3

// KnownHypothesis is one hypothesis the agent may lean on, with only its
// approved, usable evidence.
type KnownHypothesis struct {
	ID        string `json:"id"`
	Statement string `json:"statement"`
	Situation string `json:"situation,omitempty"`
	// Polarity: strength | caution(주의할 점). 주의할 점도 승인된 근거로만 들어간다.
	Polarity    string         `json:"polarity"`
	Level       persona.Level  `json:"confidence"`
	Grades      map[string]int `json:"grades"`
	Contra      int            `json:"contradicting"`
	Quotes      []string       `json:"quotes"`
	EvidenceIDs []string       `json:"-"`
}

// KnownAxis is an axis with at least one usable hypothesis ([알려진 것]).
type KnownAxis struct {
	Key        string            `json:"axis_key"`
	Label      string            `json:"label"`
	Level      persona.Level     `json:"confidence"`
	Hypotheses []KnownHypothesis `json:"hypotheses"`
}

// UnknownItem is an axis or condition without evidence ([모르는 것]).
type UnknownItem struct {
	AxisKey string `json:"axis_key"`
	Label   string `json:"label"`
	Reason  string `json:"reason"`
	// Situation is the only condition the axis has evidence for ("" = no evidence at all).
	Situation string `json:"-"`
}

// Injection is what the persona agent is told (주입 구조).
type Injection struct {
	Known   []KnownAxis   `json:"known"`
	Unknown []UnknownItem `json:"unknown"`
}

// Snapshot is rehearsals.persona_snapshot: the ids that were injected (재현용).
type Snapshot struct {
	HypothesisIDs []string `json:"hypothesisIds"`
	EvidenceIDs   []string `json:"evidenceIds"`
}

// BuildInjection builds the persona from the member's trait-axis cards. Only
// approved evidence exists in those cards (candidates live in another table
// until approved); excluded evidence and evidence approved from a sensitive
// candidate are left out as well, and a hypothesis whose confidence is
// '모름' is not used (승인된 근거와 가설만, 빈칸을 채우지 않는다).
func BuildInjection(axes []store.AxisView, sensitive map[string]bool) Injection {
	inj := Injection{Known: []KnownAxis{}, Unknown: []UnknownItem{}}
	for _, a := range axes {
		known := KnownAxis{Key: a.Key, Label: a.Label, Level: a.Confidence, Hypotheses: []KnownHypothesis{}}
		for _, h := range a.Hypotheses {
			if kh, ok := knownHypothesis(h, a.Evidence, sensitive); ok {
				known.Hypotheses = append(known.Hypotheses, kh)
			}
		}
		if len(known.Hypotheses) == 0 {
			reason := i18n.T("screen.rehearse.no_evidence")
			if len(a.Hypotheses) == 0 && a.EvidenceCount > 0 {
				reason = i18n.T("screen.rehearse.no_hypothesis") // 근거가 있는 축을 "근거 없음"이라 하지 않는다
			}
			inj.Unknown = append(inj.Unknown, UnknownItem{AxisKey: a.Key, Label: a.Label, Reason: reason})
			continue
		}
		inj.Known = append(inj.Known, known)
		if cond, ok := onlyConditional(known.Hypotheses); ok {
			inj.Unknown = append(inj.Unknown, UnknownItem{AxisKey: a.Key, Label: a.Label, Situation: cond,
				Reason: i18n.T("screen.summary.one_situation", cond)})
		}
	}
	return inj
}

func knownHypothesis(h store.HypothesisView, evidence []store.Evidence, sensitive map[string]bool) (KnownHypothesis, bool) {
	if h.Confidence == persona.Unknown {
		return KnownHypothesis{}, false
	}
	kh := KnownHypothesis{ID: h.ID, Statement: h.Statement, Polarity: h.Polarity, Level: h.Confidence, Grades: map[string]int{}, Quotes: []string{}}
	if kh.Polarity == "" {
		kh.Polarity = store.PolarityStrength
	}
	if h.Situation != nil {
		kh.Situation = *h.Situation
	}
	for _, e := range evidence {
		stance, linked := linkTo(e, h.ID)
		if !linked || e.ExcludedAt != nil || sensitive[e.ID] {
			continue
		}
		kh.EvidenceIDs = append(kh.EvidenceIDs, e.ID)
		if stance == string(persona.Contradict) {
			kh.Contra++
			continue
		}
		kh.Grades[e.Grade]++
		if len(kh.Quotes) < MaxQuotesPerHypothesis {
			kh.Quotes = append(kh.Quotes, e.Quote)
		}
	}
	return kh, len(kh.Quotes) > 0
}

func linkTo(e store.Evidence, hypothesisID string) (string, bool) {
	for _, l := range e.Links {
		if l.HypothesisID == hypothesisID {
			return l.Stance, true
		}
	}
	return "", false
}

// onlyConditional: every usable hypothesis of the axis has the same condition.
// [추정] 그 조건 밖의 상황은 '모르는 것'으로 따로 알린다(예 "마감 압박 조건에서 근거 없음").
func onlyConditional(hs []KnownHypothesis) (string, bool) {
	cond := ""
	for _, h := range hs {
		if h.Situation == "" || (cond != "" && !persona.SameSituation(cond, h.Situation)) {
			return "", false
		}
		cond = h.Situation
	}
	return cond, cond != ""
}

// Snapshot lists the injected hypothesis and evidence ids.
func (inj Injection) Snapshot() Snapshot {
	s := Snapshot{HypothesisIDs: []string{}, EvidenceIDs: []string{}}
	for _, a := range inj.Known {
		for _, h := range a.Hypotheses {
			s.HypothesisIDs = append(s.HypothesisIDs, h.ID)
			s.EvidenceIDs = append(s.EvidenceIDs, h.EvidenceIDs...)
		}
	}
	return s
}

// Texts lists every free text of the injection in a fixed order, so all of it
// is pseudonymized before it leaves. WithTexts puts them back.
func (inj Injection) Texts() []string {
	out := []string{}
	for _, a := range inj.Known {
		for _, h := range a.Hypotheses {
			out = append(out, h.Statement, h.Situation)
			out = append(out, h.Quotes...)
		}
	}
	for _, u := range inj.Unknown {
		out = append(out, u.Reason)
	}
	return out
}

// WithTexts returns a copy whose texts are p (same order as Texts).
func (inj Injection) WithTexts(p []string) Injection {
	out := Injection{Known: make([]KnownAxis, len(inj.Known)), Unknown: make([]UnknownItem, len(inj.Unknown))}
	i := 0
	for ai, a := range inj.Known {
		na := a
		na.Hypotheses = make([]KnownHypothesis, len(a.Hypotheses))
		for hi, h := range a.Hypotheses {
			nh := h
			nh.Statement, nh.Situation = p[i], p[i+1]
			nh.Quotes = append([]string{}, p[i+2:i+2+len(h.Quotes)]...)
			i += 2 + len(h.Quotes)
			na.Hypotheses[hi] = nh
		}
		out.Known[ai] = na
	}
	for ui, u := range inj.Unknown {
		nu := u
		nu.Reason = p[i]
		i++
		out.Unknown[ui] = nu
	}
	return out
}

// HasCaution reports an injected 주의할 점 hypothesis.
func (inj Injection) HasCaution() bool {
	for _, a := range inj.Known {
		for _, h := range a.Hypotheses {
			if h.Polarity == store.PolarityCaution {
				return true
			}
		}
	}
	return false
}

// hypothesis finds an injected hypothesis by id.
func (inj Injection) hypothesis(id string) (KnownAxis, KnownHypothesis, bool) {
	for _, a := range inj.Known {
		for _, h := range a.Hypotheses {
			if h.ID == id {
				return a, h, true
			}
		}
	}
	return KnownAxis{}, KnownHypothesis{}, false
}

func (inj Injection) isUnknownAxis(key string) bool {
	for _, u := range inj.Unknown {
		if u.AxisKey == key {
			return true
		}
	}
	return false
}

// WantBranches [제안값 갈래 수]: '모름'·'충돌'이 있거나 주의할 점 가설이 있으면 4개,
// 모두 '중간' 이상인 강점뿐이면 3개.
// [추정] 상황과 어느 축이 관련되는지는 서버가 알 수 없어 모든 성향 축을 본다. 주의할 점이
// 있으면 갈래 하나를 더 열어 강점 갈래를 밀어내지 않고 주의할 점 갈래가 들어갈 자리를 둔다.
func (inj Injection) WantBranches() int {
	if len(inj.Unknown) > 0 || inj.HasCaution() {
		return MaxBranches
	}
	for _, a := range inj.Known {
		if a.Level != persona.Medium && a.Level != persona.High {
			return MaxBranches
		}
	}
	return MinBranches
}
