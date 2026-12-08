package extract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/forgen-team/chiron/internal/llmjson"
)

// Errors that make the whole reply unusable. The UI shows "후보를 뽑지 못했어요"
// for these, distinct from a valid reply with zero candidates.
var (
	ErrNotJSON  = errors.New("extract: reply is not JSON")
	ErrContract = errors.New("extract: reply does not match " + ContractVersion)
)

// Reason explains why an item was dropped or a field was cleared.
type Reason string

// Reasons for dropping a whole item.
const (
	ReasonBadShape               Reason = "bad_shape" // 타입 불일치·모르는 필드
	ReasonUnknownAxis            Reason = "unknown_axis"
	ReasonAxisKindMismatch       Reason = "axis_kind_mismatch"
	ReasonBadMode                Reason = "bad_mode"
	ReasonBadGrade               Reason = "bad_grade"
	ReasonGradeModeMismatch      Reason = "grade_mode_mismatch"
	ReasonBadRelation            Reason = "bad_relation"
	ReasonMissingHypothesis      Reason = "missing_hypothesis"
	ReasonUnknownHypothesis      Reason = "unknown_hypothesis"
	ReasonHypothesisAxisMismatch Reason = "hypothesis_axis_mismatch"
	ReasonQuoteTooShort          Reason = "quote_too_short"
	ReasonQuoteTooLong           Reason = "quote_too_long"
	ReasonQuoteNotInNote         Reason = "quote_not_in_note"
	ReasonForbiddenInQuote       Reason = "forbidden_label_in_quote"
	ReasonBadQuoteKind           Reason = "bad_quote_kind"
	ReasonLevelFilled            Reason = "level_filled"
	ReasonDuplicate              Reason = "duplicate"
	ReasonTooMany                Reason = "too_many"
	// ReasonEmotionAssessment: 팀장이 쓴 감정·상태 평가 인용("번아웃 같다")이라 상태 후보로 올리지 않음(정책 3).
	ReasonEmotionAssessment Reason = "emotion_assessment"
	// ReasonExplanationNotCaution: 팀원의 해명·외부 요인("마감이 바뀌어서")이라 주의할 점으로 쌓지 않음.
	ReasonExplanationNotCaution Reason = "explanation_not_caution"
	// ReasonDirectedNotCaution: 기록의 해명이 팀장의 승인·지시("팀장 승인 후 넘겼다")라 팀원의 주의할 점이 아님.
	ReasonDirectedNotCaution Reason = "directed_not_caution"
)

// Reasons for clearing or changing one field while keeping the item.
const (
	ReasonForbiddenLabel        Reason = "forbidden_label"
	ReasonForbiddenDiagnosis    Reason = "forbidden_diagnosis"
	ReasonEmotionJudgment       Reason = "emotion_judgment"
	ReasonTotalizing            Reason = "totalizing_statement"
	ReasonSensitiveNoHypothesis Reason = "sensitive_no_hypothesis"
	ReasonDiagnosisInQuote      Reason = "diagnosis_in_quote"
	ReasonUnknownSensitiveFlag  Reason = "unknown_sensitive_flag"
	ReasonUnknownScenario       Reason = "unknown_scenario"
	ReasonRelationFieldMismatch Reason = "relation_field_mismatch"
	ReasonLevelOutOfRange       Reason = "stated_level_out_of_range"
	ReasonLevelNotSelfReport    Reason = "stated_level_not_self_report"
	ReasonLevelNotInQuote       Reason = "stated_level_not_in_quote"
	// ReasonBadPolarity: polarity 가 strength|caution 이 아니어서 strength 로 바꿈.
	ReasonBadPolarity Reason = "bad_polarity"
	// ReasonTraitJudgment: 성격·태도를 단정하는 말("게으르다", "무책임하다")이라 필드를 비움.
	ReasonTraitJudgment Reason = "trait_judgment"
	// ReasonExplanationContext: 주의할 점의 상황에 기록에 적힌 본인 설명을 붙임(사정을 떼어 내지 않게).
	ReasonExplanationContext Reason = "explanation_context"
	// ReasonGeneralization: 직접 본 행동(G1) 인용이 때·횟수 없는 습관 일반화라 팀장의 해석으로 표시함.
	ReasonGeneralization Reason = "generalization_is_interpretation"
	// ReasonStatementNoCount: 주의할 점 가설 문장에 관찰 횟수·때가 없어 습관처럼 읽혀 비움(사람이 쓴다).
	ReasonStatementNoCount Reason = "caution_statement_without_count"
	// ReasonStatementExplanation: 해명이 붙은 주의할 점의 가설 문장에도 본인 설명을 붙임.
	ReasonStatementExplanation Reason = "statement_explanation"
)

// Section names used in Rejection.
const (
	SectionCandidates      = "candidates"
	SectionStateCandidates = "state_candidates"
	SectionUnansweredAxes  = "unanswered_axes"
)

// Adjustment records one field Parse cleared or changed.
type Adjustment struct {
	Field  string `json:"field"`
	Reason Reason `json:"reason"`
}

// Rejection records one item Parse dropped ("버리고 이유를 로그").
type Rejection struct {
	Section string `json:"section"`
	Index   int    `json:"index"`
	Reason  Reason `json:"reason"`
	Detail  string `json:"detail,omitempty"`
}

// Candidate is a validated evidence candidate. Quote is the exact slice
// Note[QuoteStart:QuoteEnd] of the pseudonymized note.
type Candidate struct {
	AxisKey            string `json:"axis_key"`
	Mode               string `json:"mode"`
	Grade              string `json:"grade"`
	Quote              string `json:"quote"`
	QuoteStart         int    `json:"quote_start"`
	QuoteEnd           int    `json:"quote_end"`
	Situation          string `json:"situation,omitempty"`
	SituationNew       bool   `json:"situation_new,omitempty"` // situation_tags 에 없는 새 상황
	Behavior           string `json:"behavior,omitempty"`
	Relation           string `json:"relation"`
	Polarity           string `json:"polarity"` // strength | caution(주의할 점)
	HypothesisID       string `json:"hypothesis_id,omitempty"`
	ProposedStatement  string `json:"proposed_statement,omitempty"`
	UserInterpretation bool   `json:"user_interpretation"`
	// Explained: 기록에 본인 해명·사정이 함께 적힌 주의할 점(상황에 붙음). 승인하면 '사정 있음 — 확인 필요'로
	// 저장되어 주의할 점 개수에 들지 않고, 팀장이 확인해 올려야 센다.
	Explained      bool         `json:"explained,omitempty"`
	SensitiveFlags []string     `json:"sensitive"`
	SensitiveAxis  bool         `json:"sensitive_axis"`  // axes.sensitive (표시용)
	DefaultDiscard bool         `json:"default_discard"` // O13: 민감 내용이면 기본 버림(승인 가능)
	ScenarioID     string       `json:"scenario_id,omitempty"`
	Adjusted       []Adjustment `json:"adjusted,omitempty"`
}

// StateCandidate is a validated state-check candidate: axis and quote only.
// The level is chosen by the user; StatedLevel is set only when the member
// stated the number themselves in the quoted text (지시 8).
type StateCandidate struct {
	AxisKey     string       `json:"axis_key"`
	Quote       string       `json:"quote"`
	QuoteStart  int          `json:"quote_start"`
	QuoteEnd    int          `json:"quote_end"`
	QuoteKind   string       `json:"quote_kind"`
	StatedLevel *int         `json:"stated_level"`
	Adjusted    []Adjustment `json:"adjusted,omitempty"`
}

// Result is the validated reply.
type Result struct {
	Contract        string           `json:"contract"`
	Candidates      []Candidate      `json:"candidates"`
	StateCandidates []StateCandidate `json:"state_candidates"`
	UnansweredAxes  []string         `json:"unanswered_axes"`
	Rejected        []Rejection      `json:"rejected"`
}

type rawReply struct {
	Candidates      *[]json.RawMessage `json:"candidates"`
	UnansweredAxes  []string           `json:"unanswered_axes"`
	StateCandidates []json.RawMessage  `json:"state_candidates"`
}

// Parse validates a model reply. sentText is the user text actually sent to
// the model (Prompt.User, stored as ai_calls.sent_text) and in is the Input
// the prompt was built from.
//
// Quotes are matched against the pseudonymized note as sent, not against the
// original note: pseudo.Restore writes display names back ("⟦P3⟧" → "김지은"),
// so a restored quote need not be a substring of an original that said "지은".
// Quote, QuoteStart and QuoteEnd therefore refer to in.Note (the pseudonymized
// note) and quotes keep their tokens; the caller restores them afterwards.
//
// Items that fail validation are dropped and listed in Result.Rejected; an
// error means the reply as a whole is unusable.
func Parse(reply, sentText string, in Input) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	if err := checkSent(sentText, in.Note); err != nil {
		return Result{}, err
	}
	raw, err := decodeReply(reply)
	if err != nil {
		return Result{}, err
	}
	v := newValidator(in)
	res := Result{
		Contract:        ContractVersion,
		Candidates:      v.candidates(*raw.Candidates),
		StateCandidates: v.stateCandidates(raw.StateCandidates),
		UnansweredAxes:  v.unanswered(raw.UnansweredAxes),
	}
	res.Rejected = nonNil(v.rejected)
	return res, nil
}

// checkSent confirms note is the text the model saw: its JSON encoding (as
// BuildPrompt writes it) must appear in sentText. This catches a caller that
// passes the original note, with real names, instead of the pseudonymized one.
func checkSent(sentText, note string) error {
	enc, err := json.Marshal(note)
	if err != nil {
		return fmt.Errorf("extract: encode note: %w", err)
	}
	if !strings.Contains(sentText, string(enc)) {
		return fmt.Errorf("%w: note is not the pseudonymized text that was sent", ErrInvalidInput)
	}
	return nil
}

// decodeReply extracts the JSON object (tolerating code fences and prose via
// llmjson) and decodes it strictly: unknown top-level fields, a non-object
// reply or a missing candidates array violate the contract.
func decodeReply(reply string) (rawReply, error) {
	span, err := llmjson.TryParseJSON[json.RawMessage](reply)
	if err != nil {
		return rawReply{}, fmt.Errorf("%w: %v", ErrNotJSON, err)
	}
	var raw rawReply
	if err := decodeStrict(span, &raw); err != nil {
		return rawReply{}, fmt.Errorf("%w: %v", ErrContract, err)
	}
	if raw.Candidates == nil {
		return rawReply{}, fmt.Errorf("%w: candidates missing", ErrContract)
	}
	return raw, nil
}

// decodeStrict decodes exactly one JSON value into dst, rejecting unknown fields.
func decodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after JSON value")
	}
	return nil
}
