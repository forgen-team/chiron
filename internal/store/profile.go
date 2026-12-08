package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
)

// HypothesisView is a hypothesis with its freshly computed confidence. Only the
// level and the counts are exposed — never S⁺/S⁻ (no score on screen).
type HypothesisView struct {
	Hypothesis
	Confidence      persona.Level `json:"confidence"`
	SaidDidConflict bool          `json:"saidDidConflict"`
	SupportCount    int           `json:"supportCount"`
	ContraCount     int           `json:"contraCount"`
	SaidCount       int           `json:"saidCount"`
	DidCount        int           `json:"didCount"`
	NewestAt        *string       `json:"newestAt"`
}

// AxisView is one trait-axis card: the rolled-up confidence, evidence counts
// (말/행동), its active hypotheses and its evidence (excluded ones included,
// marked, so they can be restored).
type AxisView struct {
	Key             string        `json:"key"`
	Label           string        `json:"label"`
	Description     string        `json:"description"`
	Sensitive       bool          `json:"sensitive"`
	Confidence      persona.Level `json:"confidence"`
	SaidDidConflict bool          `json:"saidDidConflict"`
	EvidenceCount   int           `json:"evidenceCount"`
	SaidCount       int           `json:"saidCount"`
	DidCount        int           `json:"didCount"`
	NewestAt        *string       `json:"newestAt"`
	// StrengthCount·CautionCount: 계산에 들어가는 근거의 강점·주의할 점 수(목록에 둘 다 보인다).
	StrengthCount int `json:"strengthCount"`
	CautionCount  int `json:"cautionCount"`
	// ExplainedCount: 해명이 붙어 '사정 있음 — 확인 필요'인 주의할 점(CautionCount 에 들지 않음, 021).
	ExplainedCount int `json:"explainedCount"`
	// Coverage: 이 축에서 아는 정도("근거 3건"과 "근거 없음"이 함께 나오지 않게).
	// none = 근거도 가설도 없음, evidence_only = 근거는 있으나 가설 없음(가설 세우기), hypothesis = 가설 있음.
	Coverage   string           `json:"coverage"`
	Hypotheses []HypothesisView `json:"hypotheses"`
	Evidence   []Evidence       `json:"evidence"`
	// Retired are the axis' retired hypotheses (R4): listed folded, never counted.
	Retired []RetiredHypothesis `json:"retired"`
}

// Axis coverage (AxisView.Coverage).
const (
	CoverageNone         = "none"
	CoverageEvidenceOnly = "evidence_only"
	CoverageHypothesis   = "hypothesis"
)

// coverage: 가설이 있으면 hypothesis, 가설 없이 근거만 있으면 evidence_only, 둘 다 없으면 none.
// [추정] 내 판단(origin judgment)만 있는 축도 가설이 있는 것으로 본다 — 확인할 문장이 이미 있다.
func coverage(v AxisView) string {
	switch {
	case len(v.Hypotheses) > 0:
		return CoverageHypothesis
	case v.EvidenceCount > 0:
		return CoverageEvidenceOnly
	}
	return CoverageNone
}

// GradeOverrides are axis_weights grade-weight overrides by axis key.
type GradeOverrides map[string]map[persona.Grade]float64

// MemberProfile computes the member's trait-axis cards as of now. Recency
// decays with time, so this always recomputes instead of reading the cache.
func (s *SQLiteStore) MemberProfile(ctx context.Context, memberID string) ([]AxisView, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	axes, err := s.ListAxes(ctx)
	if err != nil {
		return nil, err
	}
	hyps, err := listHypotheses(ctx, s.db, memberID)
	if err != nil {
		return nil, err
	}
	evidence, err := listEvidence(ctx, s.db, `WHERE e.member_id = ?`, memberID)
	if err != nil {
		return nil, err
	}
	overrides, err := loadGradeOverrides(ctx, s.db, memberID)
	if err != nil {
		return nil, err
	}
	views, err := ComputeAxes(axes, hyps, evidence, overrides, s.now())
	if err != nil {
		return nil, err
	}
	retired, err := listRetiredHypotheses(ctx, s.db, memberID)
	if err != nil {
		return nil, err
	}
	attachRetired(views, retired)
	return views, nil
}

// ComputeAxes builds the trait-axis cards (pure: the inputs and now only).
func ComputeAxes(axes []Axis, hyps []Hypothesis, evidence []Evidence, overrides GradeOverrides, now time.Time) ([]AxisView, error) {
	views := []AxisView{}
	for _, a := range axes {
		if a.Kind != AxisTrait {
			continue
		}
		v, err := computeAxis(a, hyps, evidence, persona.DefaultParams().WithGradeWeights(overrides[a.Key]), now)
		if err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, nil
}

func computeAxis(a Axis, hyps []Hypothesis, evidence []Evidence, p persona.Params, now time.Time) (AxisView, error) {
	v := AxisView{Key: a.Key, Label: a.Label, Description: a.Description, Sensitive: a.Sensitive,
		Hypotheses: []HypothesisView{}, Evidence: []Evidence{}, Retired: []RetiredHypothesis{}}
	linksByHyp, err := linksFor(evidence, a.Key)
	if err != nil {
		return AxisView{}, err
	}
	for _, e := range evidence {
		if e.AxisKey != a.Key {
			continue
		}
		v.Evidence = append(v.Evidence, e)
		if e.ExcludedAt != nil {
			continue
		}
		v.EvidenceCount++
		switch {
		case e.ExplanationPendingCheck():
			v.ExplainedCount++
		case e.CountsAsCaution():
			v.CautionCount++
		default:
			v.StrengthCount++
		}
		if e.Mode == string(persona.Did) {
			v.DidCount++
		} else {
			v.SaidCount++
		}
		if v.NewestAt == nil || e.ObservedAt > *v.NewestAt {
			v.NewestAt = ptr(e.ObservedAt)
		}
	}
	levels := []persona.Level{}
	for _, h := range hyps {
		if h.AxisKey != a.Key {
			continue
		}
		r := persona.Confidence(deref(h.Situation), linksByHyp[h.ID], now, p)
		levels = append(levels, r.Level)
		v.SaidDidConflict = v.SaidDidConflict || r.SaidDidConflict
		v.Hypotheses = append(v.Hypotheses, HypothesisView{Hypothesis: h, Confidence: r.Level, SaidDidConflict: r.SaidDidConflict,
			SupportCount: r.SupportN, ContraCount: r.ContraN, SaidCount: r.SaidN, DidCount: r.DidN, NewestAt: timePtr(r.NewestAt)})
	}
	v.Confidence = persona.AxisLevel(levels)
	v.Coverage = coverage(v)
	return v, nil
}

// linksFor groups the axis' evidence by linked hypothesis for persona.Confidence.
func linksFor(evidence []Evidence, axisKey string) (map[string][]persona.Link, error) {
	out := map[string][]persona.Link{}
	for _, e := range evidence {
		if e.AxisKey != axisKey || len(e.Links) == 0 {
			continue
		}
		pe, err := toPersona(e)
		if err != nil {
			return nil, err
		}
		for _, l := range e.Links {
			out[l.HypothesisID] = append(out[l.HypothesisID], persona.Link{Evidence: pe, Stance: persona.Stance(l.Stance)})
		}
	}
	return out, nil
}

func toPersona(e Evidence) (persona.Evidence, error) {
	at, err := time.Parse(TimeLayout, e.ObservedAt)
	if err != nil {
		return persona.Evidence{}, fmt.Errorf("evidence %s observed_at %q: %w", e.ID, e.ObservedAt, err)
	}
	return persona.Evidence{ID: e.ID, Grade: persona.Grade(e.Grade), Mode: persona.Mode(e.Mode), ObservedAt: at,
		Situation: deref(e.Situation), Excluded: e.ExcludedAt != nil}, nil
}

// loadGradeOverrides reads axis_weights grade weights: the global row, then the
// member's row on top.
func loadGradeOverrides(ctx context.Context, q queryer, memberID string) (GradeOverrides, error) {
	rows, err := q.QueryContext(ctx, `SELECT axis_key, grade_weights FROM axis_weights
		WHERE grade_weights IS NOT NULL AND (member_id IS NULL OR member_id = ?)
		ORDER BY member_id IS NOT NULL`, memberID)
	if err != nil {
		return nil, fmt.Errorf("load axis weights: %w", err)
	}
	defer rows.Close()
	out := GradeOverrides{}
	for rows.Next() {
		var axisKey, raw string
		if err := rows.Scan(&axisKey, &raw); err != nil {
			return nil, fmt.Errorf("scan axis weights: %w", err)
		}
		var weights map[persona.Grade]float64
		if err := json.Unmarshal([]byte(raw), &weights); err != nil {
			return nil, fmt.Errorf("axis weights %s: %w", axisKey, err)
		}
		if out[axisKey] == nil {
			out[axisKey] = map[persona.Grade]float64{}
		}
		for g, w := range weights {
			if !validGrade(g) || w < 0 {
				return nil, fmt.Errorf("axis weights %s: bad entry %s=%v", axisKey, g, w)
			}
			out[axisKey][g] = w
		}
	}
	return out, rows.Err()
}

func validGrade(g persona.Grade) bool {
	for _, known := range persona.Grades {
		if g == known {
			return true
		}
	}
	return false
}

// confidenceDetail is the hypotheses.confidence_detail cache.
type confidenceDetail struct {
	Score    float64        `json:"score"`
	Contra   float64        `json:"contra"`
	SupportN int            `json:"support_n"`
	ContraN  int            `json:"contra_n"`
	Kinds    map[string]int `json:"kinds"`
	NewestAt *string        `json:"newest_at"`
}

// refreshAxisCache recomputes the confidence cache of the axis' hypotheses
// inside the caller's transaction (recompute on every change).
func (s *SQLiteStore) refreshAxisCache(ctx context.Context, tx *sql.Tx, memberID, axisKey string) error {
	hyps, err := listHypotheses(ctx, tx, memberID)
	if err != nil {
		return err
	}
	evidence, err := listEvidence(ctx, tx, `WHERE e.member_id = ? AND e.axis_key = ?`, memberID, axisKey)
	if err != nil {
		return err
	}
	overrides, err := loadGradeOverrides(ctx, tx, memberID)
	if err != nil {
		return err
	}
	p := persona.DefaultParams().WithGradeWeights(overrides[axisKey])
	now := s.now()
	linksByHyp, err := linksFor(evidence, axisKey)
	if err != nil {
		return err
	}
	for _, h := range hyps {
		if h.AxisKey != axisKey {
			continue
		}
		r := persona.Confidence(deref(h.Situation), linksByHyp[h.ID], now, p)
		detail, err := json.Marshal(confidenceDetail{Score: r.Support, Contra: r.Contra, SupportN: r.SupportN, ContraN: r.ContraN,
			Kinds: map[string]int{"said": r.SaidN, "did": r.DidN}, NewestAt: timePtr(r.NewestAt)})
		if err != nil {
			return fmt.Errorf("confidence detail: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE hypotheses SET confidence = ?, confidence_detail = ? WHERE id = ?`,
			string(r.Level), string(detail), h.ID); err != nil {
			return fmt.Errorf("update confidence cache: %w", err)
		}
		if err := syncConflictHistory(ctx, tx, h.ID, r.Level == persona.Conflict, now); err != nil {
			return err
		}
	}
	return nil
}

func ptr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func timePtr(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	return ptr(formatTime(t))
}
