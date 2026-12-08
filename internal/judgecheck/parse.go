package judgecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llmjson"
)

// Errors that make the whole reply unusable (the UI says the check failed,
// distinct from a valid reply with no findings).
var (
	ErrNotJSON  = errors.New("judgecheck: reply is not JSON")
	ErrContract = errors.New("judgecheck: reply does not match " + ContractVersion)
)

// Reason explains why a finding was dropped or a field cleared.
type Reason string

// Reasons for dropping a finding.
const (
	ReasonBadShape         Reason = "bad_shape"
	ReasonUnknownJudgment  Reason = "unknown_judgment"
	ReasonBadVerdict       Reason = "bad_verdict"
	ReasonBadSource        Reason = "bad_source"
	ReasonUnknownRef       Reason = "unknown_ref"
	ReasonAxisMismatch     Reason = "axis_mismatch"
	ReasonQuoteTooShort    Reason = "quote_too_short"
	ReasonQuoteTooLong     Reason = "quote_too_long"
	ReasonQuoteNotInSource Reason = "quote_not_in_source" // 지어낸 인용
	ReasonForbiddenInQuote Reason = "forbidden_label_in_quote"
	ReasonDuplicate        Reason = "duplicate"
	ReasonTooMany          Reason = "too_many"
)

// ReasonReasonTooLong clears a model explanation over MaxReasonRunes.
const ReasonReasonTooLong Reason = "reason_too_long"

// Adjustment records one field Parse cleared.
type Adjustment struct {
	Field  string `json:"field"`
	Reason Reason `json:"reason"`
}

// Rejection records one dropped finding.
type Rejection struct {
	Index  int    `json:"index"`
	Reason Reason `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Finding is a validated finding. Quote is the exact slice
// Text[QuoteStart:QuoteEnd] of the quoted source as sent (pseudonymized).
type Finding struct {
	Judgment   string       `json:"judgment"`
	Verdict    string       `json:"verdict"`
	Source     string       `json:"source"`
	Ref        string       `json:"ref"`
	Quote      string       `json:"quote"`
	QuoteStart int          `json:"quote_start"`
	QuoteEnd   int          `json:"quote_end"`
	Reason     string       `json:"reason,omitempty"`
	Adjusted   []Adjustment `json:"adjusted,omitempty"`
}

// Result is the validated reply.
type Result struct {
	Contract string      `json:"contract"`
	Findings []Finding   `json:"findings"`
	Rejected []Rejection `json:"rejected"`
}

type rawFinding struct {
	Judgment *string `json:"judgment"`
	Verdict  *string `json:"verdict"`
	Source   *string `json:"source"`
	Ref      *string `json:"ref"`
	Quote    *string `json:"quote"`
	Reason   *string `json:"reason"`
}

// Parse validates a model reply. sentText is the user text actually sent
// (Prompt.User) and in the Input it was built from: every quotable text of
// in must appear in sentText, so quotes are checked against what the model saw.
func Parse(reply, sentText string, in Input) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	if err := checkSent(sentText, in); err != nil {
		return Result{}, err
	}
	items, err := decodeReply(reply)
	if err != nil {
		return Result{}, err
	}
	v := newValidator(in)
	res := Result{Contract: ContractVersion, Findings: []Finding{}, Rejected: []Rejection{}}
	for i, raw := range items {
		if len(res.Findings) >= MaxFindings {
			res.Rejected = append(res.Rejected, Rejection{Index: i, Reason: ReasonTooMany})
			continue
		}
		f, r, detail := v.finding(raw)
		if r != "" {
			res.Rejected = append(res.Rejected, Rejection{Index: i, Reason: r, Detail: detail})
			continue
		}
		res.Findings = append(res.Findings, f)
	}
	return res, nil
}

// checkSent: the JSON encoding of every quotable text is in sentText.
func checkSent(sentText string, in Input) error {
	texts := []string{}
	for _, e := range in.Evidence {
		texts = append(texts, e.Quote)
	}
	for _, m := range in.Messages {
		texts = append(texts, m.Text)
	}
	for _, t := range texts {
		enc, err := json.Marshal(t)
		if err != nil {
			return fmt.Errorf("judgecheck: encode text: %w", err)
		}
		if !strings.Contains(sentText, string(enc)) {
			return fmt.Errorf("%w: a quoted text is not the pseudonymized text that was sent", ErrInvalidInput)
		}
	}
	return nil
}

// decodeReply reads the object strictly: exactly {"findings": [...]}.
func decodeReply(reply string) ([]json.RawMessage, error) {
	span, err := llmjson.TryParseJSON[json.RawMessage](reply)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotJSON, err)
	}
	var raw struct {
		Findings *[]json.RawMessage `json:"findings"`
	}
	if err := decodeStrict(span, &raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContract, err)
	}
	if raw.Findings == nil {
		return nil, fmt.Errorf("%w: findings missing", ErrContract)
	}
	return *raw.Findings, nil
}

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

type quotable struct {
	axisKey string // "" for messages
	text    string
}

type validator struct {
	judgments map[string]Judgment
	sources   map[string]map[string]quotable // source → ref → text
	seen      map[string]bool
}

func newValidator(in Input) *validator {
	v := &validator{judgments: map[string]Judgment{}, seen: map[string]bool{},
		sources: map[string]map[string]quotable{SourceEvidence: {}, SourceSlack: {}}}
	for _, j := range in.Judgments {
		v.judgments[j.Ref] = j
	}
	for _, e := range in.Evidence {
		v.sources[SourceEvidence][e.Ref] = quotable{axisKey: e.AxisKey, text: e.Quote}
	}
	for _, m := range in.Messages {
		v.sources[SourceSlack][m.Ref] = quotable{text: m.Text}
	}
	return v
}

func (v *validator) finding(raw json.RawMessage) (Finding, Reason, string) {
	var rf rawFinding
	if err := decodeStrict(raw, &rf); err != nil {
		return Finding{}, ReasonBadShape, err.Error()
	}
	if rf.Judgment == nil || rf.Verdict == nil || rf.Source == nil || rf.Ref == nil || rf.Quote == nil {
		return Finding{}, ReasonBadShape, "missing field"
	}
	src, r, detail := v.checkRefs(rf)
	if r != "" {
		return Finding{}, r, detail
	}
	start, end, r := checkQuote(src.text, *rf.Quote)
	if r != "" {
		return Finding{}, r, *rf.Quote
	}
	quote := src.text[start:end]
	if extract.HasLabelOrDiagnosis(quote) {
		return Finding{}, ReasonForbiddenInQuote, quote
	}
	key := fmt.Sprintf("%s|%s|%s|%d|%d", *rf.Judgment, *rf.Source, *rf.Ref, start, end)
	if v.seen[key] {
		return Finding{}, ReasonDuplicate, quote
	}
	v.seen[key] = true
	f := Finding{Judgment: *rf.Judgment, Verdict: *rf.Verdict, Source: *rf.Source, Ref: *rf.Ref, Quote: quote, QuoteStart: start, QuoteEnd: end}
	f.Reason, f.Adjusted = cleanReason(rf.Reason)
	return f, "", ""
}

// checkRefs validates the enums and that judgment and ref exist (evidence on the judgment's axis).
func (v *validator) checkRefs(rf rawFinding) (quotable, Reason, string) {
	j, ok := v.judgments[*rf.Judgment]
	if !ok {
		return quotable{}, ReasonUnknownJudgment, *rf.Judgment
	}
	if *rf.Verdict != VerdictSupports && *rf.Verdict != VerdictContradicts {
		return quotable{}, ReasonBadVerdict, *rf.Verdict
	}
	refs, ok := v.sources[*rf.Source]
	if !ok {
		return quotable{}, ReasonBadSource, *rf.Source
	}
	src, ok := refs[*rf.Ref]
	if !ok {
		return quotable{}, ReasonUnknownRef, *rf.Ref
	}
	if *rf.Source == SourceEvidence && src.axisKey != j.AxisKey {
		return quotable{}, ReasonAxisMismatch, *rf.Ref
	}
	return src, "", ""
}

func checkQuote(text, quote string) (int, int, Reason) {
	n := extract.QuoteRunes(quote)
	switch {
	case n < extract.MinQuoteRunes:
		return 0, 0, ReasonQuoteTooShort
	case n > extract.MaxQuoteRunes:
		return 0, 0, ReasonQuoteTooLong
	}
	start, end, ok := extract.LocateQuote(text, quote)
	if !ok {
		return 0, 0, ReasonQuoteNotInSource
	}
	return start, end, ""
}

// cleanReason keeps the model's one-line explanation only when it passes the
// forbidden-word check (금지어 "그 필드 비움") and the length limit.
func cleanReason(r *string) (string, []Adjustment) {
	if r == nil || strings.TrimSpace(*r) == "" {
		return "", nil
	}
	s := i18n.NeutralPronouns(strings.TrimSpace(*r))
	if why := extract.AgentTextViolation(s); why != "" {
		return "", []Adjustment{{Field: "reason", Reason: Reason(why)}}
	}
	if extract.OverLength(s, MaxReasonRunes) {
		return "", []Adjustment{{Field: "reason", Reason: ReasonReasonTooLong}}
	}
	return s, nil
}
