package store

import (
	"context"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
)

// 팀원 요약(페르소나) 문서 —. One screen per member, made
// deterministically from the data (no AI-written sentence, no label, score or
// rank): per trait axis what is known (medium/high hypotheses with their
// evidence), what is not certain (low/conflict hypotheses and every 내 판단 not
// yet backed), and what is unknown. Retired hypotheses are left out; state
// axes show only their latest confirmed check.

// SummaryQuotesPerHypothesis [제안값]: 가설마다 보이는 근거 인용 수(최근 것부터).
const SummaryQuotesPerHypothesis = 3

// SummaryEvidence is one evidence quote linked to a hypothesis.
type SummaryEvidence struct {
	ID         string `json:"id"`
	ObservedAt string `json:"observedAt"`
	SourceKind string `json:"sourceKind"`
	Mode       string `json:"mode"`
	Grade      string `json:"grade"`
	Quote      string `json:"quote"`
	Stance     string `json:"stance"`
	Polarity   string `json:"polarity"`
	// ExplanationCheck: 해명이 붙은 주의할 점이면 pending | confirmed(021).
	ExplanationCheck *string `json:"explanationCheck"`
}

// SummaryHypothesis is a hypothesis line of the summary.
type SummaryHypothesis struct {
	ID              string            `json:"id"`
	Statement       string            `json:"statement"`
	Situation       *string           `json:"situation"`
	Origin          string            `json:"origin"`
	Polarity        string            `json:"polarity"` // strength | caution(주의할 점)
	Judging         bool              `json:"judging"`  // 지금 규칙으로는 단정 문장(화면 표시만)
	Confidence      persona.Level     `json:"confidence"`
	SaidDidConflict bool              `json:"saidDidConflict"`
	SupportCount    int               `json:"supportCount"`
	ContraCount     int               `json:"contraCount"`
	Evidence        []SummaryEvidence `json:"evidence"`
}

// SummaryAxis is one trait axis split into the three columns.
type SummaryAxis struct {
	Key       string              `json:"key"`
	Label     string              `json:"label"`
	Sensitive bool                `json:"sensitive"`
	Known     []SummaryHypothesis `json:"known"`
	Uncertain []SummaryHypothesis `json:"uncertain"`
	Unknown   []string            `json:"unknown"`
}

// SummaryState is a state axis with its latest confirmed check (nil fields = none).
type SummaryState struct {
	AxisKey    string  `json:"axisKey"`
	Label      string  `json:"label"`
	ScaleLow   *string `json:"scaleLow"`
	ScaleHigh  *string `json:"scaleHigh"`
	CheckID    *string `json:"checkId"`
	Level      *int    `json:"level"`
	ObservedAt *string `json:"observedAt"`
	BasisNote  *string `json:"basisNote"`
	BasisMode  *string `json:"basisMode"`
}

// MemberSummary is GET /v1/members/{id}/summary.
type MemberSummary struct {
	Member      Member         `json:"member"`
	GeneratedAt string         `json:"generatedAt"`
	Axes        []SummaryAxis  `json:"axes"`
	States      []SummaryState `json:"states"`
}

// MemberSummary builds the member's summary document from the data.
func (s *SQLiteStore) MemberSummary(ctx context.Context, memberID string) (MemberSummary, error) {
	m, err := s.GetMember(ctx, memberID)
	if err != nil {
		return MemberSummary{}, err
	}
	cards, err := s.MemberProfile(ctx, memberID)
	if err != nil {
		return MemberSummary{}, err
	}
	out := MemberSummary{Member: m, GeneratedAt: formatTime(s.now()), Axes: []SummaryAxis{}}
	for _, c := range cards {
		out.Axes = append(out.Axes, SummarizeAxis(c))
	}
	out.States, err = latestStates(ctx, s.db, memberID)
	return out, err
}

// SummarizeAxis splits a trait-axis card into known / not certain / unknown (pure).
func SummarizeAxis(c AxisView) SummaryAxis {
	a := SummaryAxis{Key: c.Key, Label: c.Label, Sensitive: c.Sensitive,
		Known: []SummaryHypothesis{}, Uncertain: []SummaryHypothesis{}, Unknown: []string{}}
	for _, h := range c.Hypotheses {
		line := summaryLine(h, c.Evidence)
		switch {
		case UncheckedJudgment(h), h.Confidence == persona.Low, h.Confidence == persona.Conflict:
			a.Uncertain = append(a.Uncertain, line)
		case h.Confidence == persona.Medium, h.Confidence == persona.High:
			a.Known = append(a.Known, line)
		default:
			a.Unknown = append(a.Unknown, i18n.T("screen.summary.weak_basis", h.Statement))
		}
	}
	a.Unknown = append(a.Unknown, axisGaps(c, a)...)
	return a
}

// axisGaps are the rule-made '모르는 것' lines of an axis (the axis panel's rules).
func axisGaps(c AxisView, a SummaryAxis) []string {
	out := []string{}
	switch {
	case c.EvidenceCount == 0 && len(a.Uncertain) > 0:
		out = append(out, i18n.T("screen.summary.judgment_only"))
	case c.EvidenceCount == 0:
		out = append(out, i18n.T("screen.summary.no_evidence"))
	case len(c.Hypotheses) == 0:
		// 근거가 있는데 "근거 없음"이라 하지 않는다 — 빠진 것은 가설이다.
		out = append(out, i18n.T(i18n.Plural(c.EvidenceCount, "screen.summary.no_hypothesis_one", "screen.summary.no_hypothesis_other"), c.EvidenceCount))
	}
	if c.EvidenceCount > 0 && c.DidCount == 0 {
		out = append(out, i18n.T("screen.summary.no_did"))
	}
	cond, only := "", len(a.Known) > 0
	for _, h := range a.Known {
		if h.Situation == nil || (cond != "" && !persona.SameSituation(cond, *h.Situation)) {
			only = false
			break
		}
		cond = *h.Situation
	}
	if only {
		out = append(out, i18n.T("screen.summary.one_situation", cond))
	}
	return out
}

func summaryLine(h HypothesisView, evidence []Evidence) SummaryHypothesis {
	line := SummaryHypothesis{ID: h.ID, Statement: h.Statement, Situation: h.Situation, Origin: h.Origin, Polarity: h.Polarity, Judging: h.Judging, Confidence: h.Confidence,
		SaidDidConflict: h.SaidDidConflict, SupportCount: h.SupportCount, ContraCount: h.ContraCount, Evidence: []SummaryEvidence{}}
	for _, e := range evidence { // newest first
		if e.ExcludedAt != nil || len(line.Evidence) >= SummaryQuotesPerHypothesis {
			continue
		}
		for _, l := range e.Links {
			if l.HypothesisID == h.ID {
				line.Evidence = append(line.Evidence, SummaryEvidence{ID: e.ID, ObservedAt: e.ObservedAt, SourceKind: e.SourceKind,
					Mode: e.Mode, Grade: e.Grade, Quote: e.Quote, Stance: l.Stance, Polarity: e.Polarity, ExplanationCheck: e.ExplanationCheck})
			}
		}
	}
	return line
}

// latestStates is every state axis with its newest confirmed check (not
// excluded, not overwritten — the rule), or empty fields when none.
func latestStates(ctx context.Context, q queryer, memberID string) ([]SummaryState, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.key, a.label, a.scale_low, a.scale_high, c.id, c.level, c.observed_at, c.basis_note, c.basis_mode
		FROM axes a LEFT JOIN state_checks c ON c.id = (
			SELECT x.id FROM state_checks x WHERE x.member_id = ? AND x.axis_key = a.key AND x.excluded_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM state_checks n WHERE n.supersedes_id = x.id)
			ORDER BY x.observed_at DESC, x.created_at DESC, x.id DESC LIMIT 1)
		WHERE a.kind = 'state' ORDER BY a.sort, a.key`, memberID)
	if err != nil {
		return nil, fmt.Errorf("latest states: %w", err)
	}
	defer rows.Close()
	out := []SummaryState{}
	for rows.Next() {
		var st SummaryState
		if err := rows.Scan(&st.AxisKey, &st.Label, &st.ScaleLow, &st.ScaleHigh, &st.CheckID, &st.Level, &st.ObservedAt, &st.BasisNote, &st.BasisMode); err != nil {
			return nil, fmt.Errorf("scan latest state: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
