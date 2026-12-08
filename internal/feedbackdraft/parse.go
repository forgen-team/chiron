package feedbackdraft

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

// Errors that make the whole reply unusable (the draft falls back to the rule-based one).
var (
	ErrNotJSON  = errors.New("feedbackdraft: reply is not JSON")
	ErrContract = errors.New("feedbackdraft: reply does not match " + ContractVersion)
)

// Reason explains why an item was dropped or a field cleared.
type Reason string

// Reasons for dropping an item.
const (
	ReasonBadShape         Reason = "bad_shape"
	ReasonNoEvidence       Reason = "no_evidence"   // 근거 id 없음
	ReasonUnknownRef       Reason = "unknown_ref"   // 보낸 적 없는 근거 id(다른 팀원·승인 안 된 것·다른 쪽)
	ReasonTooManyRefs      Reason = "too_many_refs" // 근거 4개 이상
	ReasonQuoteTooShort    Reason = "quote_too_short"
	ReasonQuoteTooLong     Reason = "quote_too_long"
	ReasonQuoteNotInSource Reason = "quote_not_in_source" // 지어낸 인용
	ReasonEmptySentence    Reason = "empty_sentence"
	ReasonSentenceTooLong  Reason = "sentence_too_long"
	ReasonForbidden        Reason = "forbidden" // 감정·성격 단정·진단명·라벨(상황·행동·인용)
	ReasonDuplicate        Reason = "duplicate"
	ReasonTooMany          Reason = "too_many"
)

// MaxRefs is how many evidence one item may cite.
const MaxRefs = 3

// Adjustment records one field Parse cleared (the impact).
type Adjustment struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// Rejection records one dropped item.
type Rejection struct {
	Index  int    `json:"index"`
	Reason Reason `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Item is a validated SBI item. Refs are the cited evidence refs (as sent);
// Quote is the exact slice of the sent text of Refs[QuoteRef].
type Item struct {
	Refs      []string     `json:"refs"`
	Situation string       `json:"situation"`
	Behavior  string       `json:"behavior"`
	Impact    string       `json:"impact"`
	Quote     string       `json:"quote"`
	QuoteRef  string       `json:"quote_ref"`
	Adjusted  []Adjustment `json:"adjusted,omitempty"`
}

// Result is the validated reply.
type Result struct {
	Contract string      `json:"contract"`
	Items    []Item      `json:"items"`
	Rejected []Rejection `json:"rejected"`
}

type rawItem struct {
	Evidence  *[]string `json:"evidence"`
	Situation *string   `json:"situation"`
	Behavior  *string   `json:"behavior"`
	Impact    *string   `json:"impact"`
	Quote     *string   `json:"quote"`
}

// Parse validates a model reply. sentText is the user text actually sent
// (Prompt.User) and in the Input it was built from: every evidence quote of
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
	res := Result{Contract: ContractVersion, Items: []Item{}, Rejected: []Rejection{}}
	for i, raw := range items {
		if len(res.Items) >= MaxItems {
			res.Rejected = append(res.Rejected, Rejection{Index: i, Reason: ReasonTooMany})
			continue
		}
		it, r, detail := v.item(raw)
		if r != "" {
			res.Rejected = append(res.Rejected, Rejection{Index: i, Reason: r, Detail: detail})
			continue
		}
		res.Items = append(res.Items, it)
	}
	return res, nil
}

// checkSent: the JSON encoding of every evidence quote is in sentText.
func checkSent(sentText string, in Input) error {
	for _, e := range in.Evidence {
		enc, err := json.Marshal(e.Quote)
		if err != nil {
			return fmt.Errorf("feedbackdraft: encode text: %w", err)
		}
		if !strings.Contains(sentText, string(enc)) {
			return fmt.Errorf("%w: an evidence quote is not the pseudonymized text that was sent", ErrInvalidInput)
		}
	}
	return nil
}

// decodeReply reads the object strictly: exactly {"items": [...]}.
func decodeReply(reply string) ([]json.RawMessage, error) {
	span, err := llmjson.TryParseJSON[json.RawMessage](reply)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotJSON, err)
	}
	var raw struct {
		Items *[]json.RawMessage `json:"items"`
	}
	if err := decodeStrict(span, &raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContract, err)
	}
	if raw.Items == nil {
		return nil, fmt.Errorf("%w: items missing", ErrContract)
	}
	return *raw.Items, nil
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

type validator struct {
	quotes map[string]string // ref → evidence quote as sent
	seen   map[string]bool
}

func newValidator(in Input) *validator {
	v := &validator{quotes: map[string]string{}, seen: map[string]bool{}}
	for _, e := range in.Evidence {
		v.quotes[e.Ref] = e.Quote
	}
	return v
}

func (v *validator) item(raw json.RawMessage) (Item, Reason, string) {
	var ri rawItem
	if err := decodeStrict(raw, &ri); err != nil {
		return Item{}, ReasonBadShape, err.Error()
	}
	if ri.Situation == nil || ri.Behavior == nil || ri.Quote == nil {
		return Item{}, ReasonBadShape, "missing field"
	}
	refs, r, detail := v.checkRefs(ri.Evidence)
	if r != "" {
		return Item{}, r, detail
	}
	quote, quoteRef, r := v.checkQuote(refs, *ri.Quote)
	if r != "" {
		return Item{}, r, *ri.Quote
	}
	it := Item{Refs: refs, Quote: quote, QuoteRef: quoteRef}
	for _, f := range []struct {
		dst *string
		src string
	}{{&it.Situation, *ri.Situation}, {&it.Behavior, *ri.Behavior}} {
		s, r := checkSentence(f.src)
		if r != "" {
			return Item{}, r, f.src
		}
		*f.dst = s
	}
	it.Impact, it.Adjusted = cleanImpact(ri.Impact)
	key := strings.Join(refs, ",") + "|" + it.Behavior
	if v.seen[key] {
		return Item{}, ReasonDuplicate, it.Behavior
	}
	v.seen[key] = true
	return it, "", ""
}

// checkRefs: 1..MaxRefs refs, each one the server sent, no repeats.
func (v *validator) checkRefs(refs *[]string) ([]string, Reason, string) {
	if refs == nil || len(*refs) == 0 {
		return nil, ReasonNoEvidence, ""
	}
	if len(*refs) > MaxRefs {
		return nil, ReasonTooManyRefs, ""
	}
	out := []string{}
	seen := map[string]bool{}
	for _, ref := range *refs {
		if _, ok := v.quotes[ref]; !ok {
			return nil, ReasonUnknownRef, ref
		}
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out, "", ""
}

// checkQuote finds the quote in one of the cited evidence texts (as sent).
func (v *validator) checkQuote(refs []string, quote string) (string, string, Reason) {
	n := extract.QuoteRunes(quote)
	switch {
	case n < extract.MinQuoteRunes:
		return "", "", ReasonQuoteTooShort
	case n > extract.MaxQuoteRunes:
		return "", "", ReasonQuoteTooLong
	}
	for _, ref := range refs {
		text := v.quotes[ref]
		if start, end, ok := extract.LocateQuote(text, quote); ok {
			q := text[start:end]
			if extract.HasLabelOrDiagnosis(q) {
				return "", "", ReasonForbidden
			}
			return q, ref, ""
		}
	}
	return "", "", ReasonQuoteNotInSource
}

// checkSentence: a situation or behaviour must be there, short, and free of
// emotion, personality and diagnosis words (the item is dropped otherwise).
func checkSentence(s string) (string, Reason) {
	s = i18n.NeutralPronouns(strings.TrimSpace(s)) // 영어 문장의 he/she 짐작 → they
	switch {
	case s == "":
		return "", ReasonEmptySentence
	case extract.OverLength(s, MaxSentenceRunes):
		return "", ReasonSentenceTooLong
	case Violation(s) != "":
		return "", ReasonForbidden
	}
	return s, ""
}

// cleanImpact keeps the impact only when it passes the same checks; otherwise
// it is cleared (the owner fills it in) and the reason recorded.
func cleanImpact(p *string) (string, []Adjustment) {
	if p == nil || strings.TrimSpace(*p) == "" {
		return "", nil
	}
	s := i18n.NeutralPronouns(strings.TrimSpace(*p))
	if why := Violation(s); why != "" {
		return "", []Adjustment{{Field: "impact", Reason: why}}
	}
	if extract.OverLength(s, MaxSentenceRunes) {
		return "", []Adjustment{{Field: "impact", Reason: string(ReasonSentenceTooLong)}}
	}
	return s, nil
}

// Violation is why a draft sentence may not stay ("" when it may): the
// extraction boundary (emotion, personality judgment, totalizing, label,
// diagnosis — internal/extract/forbidden.go), for strength and improvement alike.
func Violation(s string) string {
	if why := extract.AgentTextViolation(s); why != "" {
		return why
	}
	if extract.HasLabelOrDiagnosis(s) {
		return string(ReasonForbidden)
	}
	return ""
}
