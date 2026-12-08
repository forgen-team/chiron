package extract

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

type validator struct {
	in        Input
	note      normText
	axes      map[string]Axis
	hyps      map[string]Hypothesis
	scenarios map[string]bool
	tags      map[string]bool
	rejected  []Rejection
}

func newValidator(in Input) *validator {
	v := &validator{
		in:        in,
		note:      normalize(in.Note),
		axes:      make(map[string]Axis, len(in.Axes)),
		hyps:      make(map[string]Hypothesis, len(in.ActiveHypotheses)),
		scenarios: make(map[string]bool, len(in.AskedItems)),
		tags:      make(map[string]bool, len(in.SituationTags)),
	}
	for _, a := range in.Axes {
		v.axes[a.Key] = a
	}
	for _, h := range in.ActiveHypotheses {
		v.hyps[h.ID] = h
	}
	for _, it := range in.AskedItems {
		v.scenarios[it.ScenarioID] = true
	}
	for _, t := range in.SituationTags {
		v.tags[t] = true
	}
	return v
}

func (v *validator) reject(section string, i int, r Reason, detail string) {
	v.rejected = append(v.rejected, Rejection{Section: section, Index: i, Reason: r, Detail: detail})
}

type rawCandidate struct {
	AxisKey            string   `json:"axis_key"`
	Mode               string   `json:"mode"`
	Grade              string   `json:"grade"`
	Quote              string   `json:"quote"`
	Situation          *string  `json:"situation"`
	Behavior           *string  `json:"behavior"`
	Relation           string   `json:"relation"`
	Polarity           *string  `json:"polarity"`
	HypothesisID       *string  `json:"hypothesis_id"`
	ProposedStatement  *string  `json:"proposed_statement"`
	UserInterpretation bool     `json:"user_interpretation"`
	Sensitive          []string `json:"sensitive"`
	ScenarioID         *string  `json:"scenario_id"`
}

// gradeMode is the mode each grade implies (등급 표: G1 행동 관찰, G2~G4 말).
// [추정] G5 전언은 사용자가 직접 본 행동이 아니므로 said 로 본다. 등급과 말/행동이
// 어긋나면 확신도 계산(has_did·w_g)이 틀어지므로 후보를 버린다.
var gradeMode = map[string]string{
	GradeG1: ModeDid, GradeG2: ModeSaid, GradeG3: ModeSaid, GradeG4: ModeSaid, GradeG5: ModeSaid,
}

func (v *validator) candidates(raws []json.RawMessage) []Candidate {
	out := []Candidate{}
	seen := map[string]bool{}
	for i, raw := range raws {
		c, r, detail := v.candidate(raw)
		if r == "" {
			key := fmt.Sprintf("%s|%d|%d", c.AxisKey, c.QuoteStart, c.QuoteEnd)
			switch {
			case seen[key]:
				r = ReasonDuplicate
			case len(out) >= MaxCandidates:
				r = ReasonTooMany
			}
			seen[key] = true
		}
		if r != "" {
			v.reject(SectionCandidates, i, r, detail)
			continue
		}
		out = append(out, c)
	}
	return out
}

// candidate validates one item. A non-empty Reason means drop it.
func (v *validator) candidate(raw json.RawMessage) (Candidate, Reason, string) {
	var rc rawCandidate
	if err := decodeStrict(raw, &rc); err != nil {
		return Candidate{}, ReasonBadShape, err.Error()
	}
	if r, d := v.checkEnums(rc); r != "" {
		return Candidate{}, r, d
	}
	if r, d := v.checkHypothesis(rc); r != "" {
		return Candidate{}, r, d
	}
	start, end, r := v.checkQuote(rc.Quote)
	if r != "" {
		return Candidate{}, r, rc.Quote
	}
	quote := v.in.Note[start:end]
	if hasLabel(quote) {
		return Candidate{}, ReasonForbiddenInQuote, quote
	}
	c := Candidate{
		AxisKey: rc.AxisKey, Mode: rc.Mode, Grade: rc.Grade, Relation: rc.Relation,
		Quote: quote, QuoteStart: start, QuoteEnd: end,
		UserInterpretation: rc.UserInterpretation,
		SensitiveAxis:      v.axes[rc.AxisKey].Sensitive,
	}
	v.fillFields(&c, rc)
	// 해명·외부 요인은 그 일의 사정이지 성향 근거가 아니다 — 주의할 점으로 쌓지 않는다.
	// 강점으로 바꾸지도 않고 버린다(사유는 Rejected 에 남는다).
	if c.Polarity == PolarityCaution && isExplanation(c.Mode, c.Quote, deref(rc.Behavior)) {
		return Candidate{}, ReasonExplanationNotCaution, c.Quote
	}
	// 해명 문장 자체·팀장이 승인·지시한 일은 버리고, 그 밖의 해명은 상황에 붙여 사정을 남긴다.
	if c.Polarity == PolarityCaution {
		if r := v.explanationContext(&c); r != "" {
			return Candidate{}, r, c.Quote
		}
	}
	return c, "", ""
}

func (v *validator) checkEnums(rc rawCandidate) (Reason, string) {
	axis, ok := v.axes[rc.AxisKey]
	switch {
	case !ok:
		return ReasonUnknownAxis, rc.AxisKey
	case axis.Kind != AxisTrait:
		return ReasonAxisKindMismatch, rc.AxisKey
	case rc.Mode != ModeSaid && rc.Mode != ModeDid:
		return ReasonBadMode, rc.Mode
	}
	want, ok := gradeMode[rc.Grade]
	switch {
	case !ok:
		return ReasonBadGrade, rc.Grade
	case want != rc.Mode:
		return ReasonGradeModeMismatch, rc.Grade + "/" + rc.Mode
	}
	switch rc.Relation {
	case RelationSupport, RelationContradict, RelationNew:
		return "", ""
	}
	return ReasonBadRelation, rc.Relation
}

// checkHypothesis enforces "hypothesis_id 는 입력 목록에 있는 것만".
// [추정] support/contradict 인데 id 가 없거나 다른 축 가설이면, 어느 가설에 붙일지
// 서버가 고를 수 없으므로 후보를 버린다.
func (v *validator) checkHypothesis(rc rawCandidate) (Reason, string) {
	if rc.Relation == RelationNew {
		return "", ""
	}
	id := deref(rc.HypothesisID)
	if id == "" {
		return ReasonMissingHypothesis, rc.Relation
	}
	h, ok := v.hyps[id]
	if !ok {
		return ReasonUnknownHypothesis, id
	}
	if h.AxisKey != rc.AxisKey {
		return ReasonHypothesisAxisMismatch, id
	}
	return "", ""
}

// checkQuote returns the byte span of the quote in the note.
func (v *validator) checkQuote(q string) (int, int, Reason) {
	n := quoteRunes(q)
	switch {
	case n < MinQuoteRunes:
		return 0, 0, ReasonQuoteTooShort
	case n > MaxQuoteRunes:
		return 0, 0, ReasonQuoteTooLong
	}
	start, end, ok := v.note.locate(q)
	if !ok {
		return 0, 0, ReasonQuoteNotInNote
	}
	return start, end, ""
}

// fillFields copies the optional fields, clearing the ones that break the
// guardrails (금지어 "그 필드 비움", 지시 5·6).
func (v *validator) fillFields(c *Candidate, rc rawCandidate) {
	c.SensitiveFlags = v.sensitiveFlags(c, rc.Sensitive)
	if hasDiagnosis(c.Quote) && !slices.Contains(c.SensitiveFlags, SensHealth) {
		// [추정] 인용은 비울 수 없어 버리는 대신 민감(health)으로 돌려 기본 버림에 둔다.
		c.SensitiveFlags = append(c.SensitiveFlags, SensHealth)
		c.adjust("sensitive", ReasonDiagnosisInQuote)
	}
	c.DefaultDiscard = len(c.SensitiveFlags) > 0
	c.Polarity = c.polarity(rc.Polarity, v.hyps[deref(rc.HypothesisID)])

	c.Situation = c.aiText("situation", deref(rc.Situation))
	c.SituationNew = c.Situation != "" && !v.tags[c.Situation]
	c.Behavior = c.aiText("behavior", deref(rc.Behavior))

	c.ProposedStatement = c.aiText("proposed_statement", c.relationStatement(rc))

	if sid := deref(rc.ScenarioID); sid != "" {
		if v.scenarios[sid] {
			c.ScenarioID = sid
		} else {
			c.adjust("scenario_id", ReasonUnknownScenario)
		}
	}
}

// relationStatement keeps hypothesis_id for support/contradict and the
// proposed statement for new (지시 6), and drops the statement for
// sensitive content (지시 5: 민감 내용은 가설을 만들지 않는다).
func (c *Candidate) relationStatement(rc rawCandidate) string {
	statement := deref(rc.ProposedStatement)
	id := deref(rc.HypothesisID)
	switch {
	case c.Relation == RelationNew && id != "":
		c.adjust("hypothesis_id", ReasonRelationFieldMismatch)
	case c.Relation != RelationNew:
		c.HypothesisID = id
		if statement != "" {
			c.adjust("proposed_statement", ReasonRelationFieldMismatch)
		}
		return ""
	}
	if statement != "" && c.DefaultDiscard {
		c.adjust("proposed_statement", ReasonSensitiveNoHypothesis)
		return ""
	}
	return statement
}

// polarity keeps strength|caution. A missing field (a user-replaced prompt
// written before 015) takes the polarity of the hypothesis it supports, else
// strength, without a note; any other value becomes strength with an
// Adjustment, so the owner sees it and can change it on approval.
func (c *Candidate) polarity(p *string, h Hypothesis) string {
	v := strings.ToLower(deref(p))
	switch v {
	case PolarityStrength, PolarityCaution:
		return v
	case "":
		if c.Relation == RelationSupport && h.Polarity == PolarityCaution {
			return PolarityCaution
		}
		return PolarityStrength
	}
	c.adjust("polarity", ReasonBadPolarity)
	return PolarityStrength
}

func (c *Candidate) adjust(field string, r Reason) {
	c.Adjusted = append(c.Adjusted, Adjustment{Field: field, Reason: r})
}

// aiText returns s, or "" with an Adjustment when it contains forbidden terms.
func (c *Candidate) aiText(field, s string) string {
	s = i18n.NeutralPronouns(strings.TrimSpace(s)) // 영어 문장의 he/she 짐작 → they
	if s == "" {
		return ""
	}
	if r := aiTextViolation(s); r != "" {
		c.adjust(field, r)
		return ""
	}
	return s
}

func (v *validator) sensitiveFlags(c *Candidate, flags []string) []string {
	out := []string{}
	for _, f := range flags {
		f = strings.ToLower(strings.TrimSpace(f))
		if f == "" {
			continue
		}
		if !slices.Contains(SensitiveKinds, f) {
			c.adjust("sensitive", ReasonUnknownSensitiveFlag)
			f = SensOther
		}
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

func (v *validator) unanswered(keys []string) []string {
	out := []string{}
	for i, k := range keys {
		if _, ok := v.axes[k]; !ok {
			v.reject(SectionUnansweredAxes, i, ReasonUnknownAxis, k)
			continue
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}
