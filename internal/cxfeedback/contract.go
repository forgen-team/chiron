// Package cxfeedback is 'CX 피드백으로 본 업무 결과':
// the Mac collector uploads the messages of the designated CX Slack channels
// and the merged PRs of the designated GitHub repositories (metadata only);
// the AI proposes, per message, which feature it is about and what kind it
// is (praise · question · complaint · bug) with a confidence; the owner
// confirms each one. Only confirmed messages are counted.
//
// Contract chiron.cxlink.v1 (strict JSON). The model only points at refs;
// the server checks refs, enums, the confidence range and that a feature was
// released (merged) no later than the message. The evidence links (the
// message's Slack link, the feature's PR links) come from the server, never
// from the model. Everything leaves through aisend (pseudonymized).
package cxfeedback

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llmjson"
)

// ContractVersion names the prompt/response contract.
const ContractVersion = "chiron.cxlink.v1"

// MaxReasonRunes: the model's one-line reason; longer ones are cleared.
const MaxReasonRunes = 120

// Kinds in a reply (store.CXPraise …, plus "none" = not feedback).
var replyKinds = map[string]bool{"praise": true, "question": true, "complaint": true, "bug": true, "none": true}

// Feature is a feature offered as a candidate (texts pseudonymized).
type Feature struct {
	Ref        string   `json:"ref"`
	Title      string   `json:"title"`
	ReleasedOn string   `json:"released_on"` // YYYY-MM-DD
	PRs        []string `json:"prs"`         // PR titles
}

// Feedback is one CX message (text pseudonymized).
type Feedback struct {
	Ref      string `json:"ref"`
	PostedOn string `json:"posted_on"` // YYYY-MM-DD
	Text     string `json:"text"`
}

// Input is the prompt input.
type Input struct {
	Features []Feature  `json:"features"`
	Feedback []Feedback `json:"feedback"`
}

// ErrInvalidInput: the caller built a broken input (a bug, not a model failure).
var ErrInvalidInput = errors.New("cxfeedback: invalid input")

// Validate: at least one message, refs present and unique.
func (in Input) Validate() error {
	if len(in.Feedback) == 0 {
		return fmt.Errorf("%w: no feedback", ErrInvalidInput)
	}
	seen := map[string]bool{}
	refs := []string{}
	for _, f := range in.Features {
		refs = append(refs, f.Ref)
	}
	for _, f := range in.Feedback {
		refs = append(refs, f.Ref)
	}
	for _, r := range refs {
		if r == "" || seen[r] {
			return fmt.Errorf("%w: empty or repeated ref %q", ErrInvalidInput, r)
		}
		seen[r] = true
	}
	return nil
}

// DefaultSystemPrompt is the fixed instruction.
const DefaultSystemPrompt = `너는 고객 응대(CX) 채널에 들어온 글을 출시한 기능과 이어 보는 도우미다. 계약: ` + ContractVersion + `.
1. feedback 의 글마다 정확히 하나의 결과를 낸다. 그 글이 어느 기능(features)에 대한 것인지 feature 에 ref 를 쓴다. 근거가 약하거나 여러 기능에 걸치면 null 로 둔다 — 억지로 잇지 않는다.
2. 기능은 그 글이 쓰인 날(posted_on) 또는 그 전에 출시된(released_on) 것만 고를 수 있다.
3. kind 는 praise(칭찬)·question(문의)·complaint(불만)·bug(버그 신고)·none(피드백이 아닌 글: 공지·잡담·내부 연락) 중 하나.
4. confidence 는 0~1 사이 숫자로, 기능 연결과 종류가 맞을 가능성이다. 글에 기능 이름이나 화면·동작이 분명히 나오면 높게, 짐작이면 낮게.
5. reason 은 한 문장(최대 120자)으로, 글에 쓰인 말 중 무엇이 그 기능·종류를 가리키는지만 쓴다. 기능을 만든 사람이나 고객을 평가하지 않고, 감정·성격을 추론하지 않는다. 쓸 말이 없으면 null.
6. 출력은 JSON 하나만: {"links":[{"feedback":"q1","feature":"f1|null","kind":"praise|question|complaint|bug|none","confidence":0.0,"reason":"…|null"}]}. 다른 필드를 넣지 않는다.`

// SystemPrompt is the instruction for lang (i18n.AILang by default):
// DefaultSystemPrompt for Korean; for English the reason limit doubles and
// the output rule is added.
func SystemPrompt(lang string) string {
	return i18n.AIPrompt(lang, DefaultSystemPrompt, extract.LimitPair(MaxReasonRunes)...)
}

// Prompt is the outbound text pair.
type Prompt struct {
	System string
	User   string
}

// BuildPrompt renders the input as the user message (one JSON object).
func BuildPrompt(in Input) (Prompt, error) {
	if err := in.Validate(); err != nil {
		return Prompt{}, err
	}
	if in.Features == nil {
		in.Features = []Feature{}
	}
	body := struct {
		Contract string `json:"contract"`
		Input
	}{Contract: ContractVersion, Input: in}
	b, err := json.Marshal(body)
	if err != nil {
		return Prompt{}, fmt.Errorf("cxfeedback: encode input: %w", err)
	}
	return Prompt{System: SystemPrompt(i18n.AILang()), User: "다음 CX 글을 기능과 이어 보고 종류를 골라 줘.\n" + string(b)}, nil
}

// Errors that make the whole reply unusable.
var (
	ErrNotJSON  = errors.New("cxfeedback: reply is not JSON")
	ErrContract = errors.New("cxfeedback: reply does not match " + ContractVersion)
)

// Reason codes for dropped links and cleared fields.
const (
	ReasonBadShape        = "bad_shape"
	ReasonUnknownFeedback = "unknown_feedback"
	ReasonDuplicate       = "duplicate"
	ReasonBadKind         = "bad_kind"
	ReasonBadConfidence   = "bad_confidence"
	// Field adjustments (the link stays, the field is cleared).
	ReasonUnknownFeature = "unknown_feature"
	ReasonFeatureTooLate = "feature_after_feedback"
	ReasonNotFeedback    = "none_has_no_feature"
	ReasonReasonTooLong  = "reason_too_long"
	ReasonPersonJudgment = "person_judgment"
)

// Link is a validated candidate.
type Link struct {
	Feedback   string   `json:"feedback"`
	Feature    *string  `json:"feature"`
	Kind       string   `json:"kind"`
	Confidence float64  `json:"confidence"`
	Reason     *string  `json:"reason"`
	Adjusted   []string `json:"adjusted,omitempty"`
}

// Rejection is a dropped item of the reply.
type Rejection struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

// Result is the validated reply.
type Result struct {
	Contract string      `json:"contract"`
	Links    []Link      `json:"links"`
	Rejected []Rejection `json:"rejected"`
}

type rawLink struct {
	Feedback   *string          `json:"feedback"`
	Feature    *string          `json:"feature"`
	Kind       *string          `json:"kind"`
	Confidence *json.RawMessage `json:"confidence"`
	Reason     *string          `json:"reason"`
}

// personWords: a reason that judges the people who built the feature (or the
// customer) is cleared — the tool measures features, not people (원칙).
var personWords = []string{"책임", "탓", "무능", "실력", "능력", "게으", "성의", "개발자가", "만든 사람", "담당자가"}

// personWordsEN is the English pair (whole words, any case). Both lists are
// always checked, whatever language the model was told to write in.
// [추정] "the developer(s)"·"whoever built" 처럼 만든 사람을 가리키는 말과 탓·능력 낱말.
var personWordsEN = regexp.MustCompile(`(?i)\b(?:blam(?:e|es|ed|ing)|fault|at fault|responsib(?:le|ility)|incompeten(?:t|ce)|` +
	`unskilled|skill(?:s|ed)?|abilit(?:y|ies)|capab(?:le|ility)|competen(?:t|ce)|laz(?:y|iness)|careless(?:ness)?|sloppy|` +
	`the (?:developers?|engineers?|devs?|author|owner|person in charge|people in charge)|` +
	`(?:whoever|the (?:person|people|team|one)) (?:who|that) (?:built|made|wrote|shipped|owns)|` +
	`(?:developer|engineer|dev)s? (?:who|that) (?:built|made|wrote|shipped))\b`)

// Parse validates a model reply against the input it was built from.
func Parse(reply string, in Input) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	span, err := llmjson.TryParseJSON[json.RawMessage](reply)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrNotJSON, err)
	}
	var raw struct {
		Links *[]json.RawMessage `json:"links"`
	}
	if err := decodeStrict(span, &raw); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrContract, err)
	}
	if raw.Links == nil {
		return Result{}, fmt.Errorf("%w: links missing", ErrContract)
	}
	features := map[string]Feature{}
	for _, f := range in.Features {
		features[f.Ref] = f
	}
	feedback := map[string]Feedback{}
	for _, f := range in.Feedback {
		feedback[f.Ref] = f
	}
	res := Result{Contract: ContractVersion, Links: []Link{}, Rejected: []Rejection{}}
	seen := map[string]bool{}
	for i, item := range *raw.Links {
		l, reason := validLink(item, features, feedback)
		if reason == "" && seen[l.Feedback] {
			reason = ReasonDuplicate
		}
		if reason != "" {
			res.Rejected = append(res.Rejected, Rejection{Index: i, Reason: reason})
			continue
		}
		seen[l.Feedback] = true
		res.Links = append(res.Links, l)
	}
	return res, nil
}

func validLink(item json.RawMessage, features map[string]Feature, feedback map[string]Feedback) (Link, string) {
	var r rawLink
	if err := decodeStrict(item, &r); err != nil || r.Feedback == nil || r.Kind == nil || r.Confidence == nil {
		return Link{}, ReasonBadShape
	}
	fb, ok := feedback[*r.Feedback]
	if !ok {
		return Link{}, ReasonUnknownFeedback
	}
	if !replyKinds[*r.Kind] {
		return Link{}, ReasonBadKind
	}
	var conf float64
	if json.Unmarshal(*r.Confidence, &conf) != nil || conf < 0 || conf > 1 {
		return Link{}, ReasonBadConfidence
	}
	l := Link{Feedback: fb.Ref, Kind: *r.Kind, Confidence: conf}
	if r.Feature != nil && *r.Feature != "" && *r.Feature != "null" {
		f, ok := features[*r.Feature]
		switch {
		case !ok:
			l.Adjusted = append(l.Adjusted, ReasonUnknownFeature)
		case l.Kind == "none":
			l.Adjusted = append(l.Adjusted, ReasonNotFeedback)
		case f.ReleasedOn > fb.PostedOn:
			l.Adjusted = append(l.Adjusted, ReasonFeatureTooLate)
		default:
			ref := f.Ref
			l.Feature = &ref
		}
	}
	if r.Reason != nil {
		reason := strings.TrimSpace(*r.Reason)
		switch {
		case reason == "":
		case extract.OverLength(reason, MaxReasonRunes):
			l.Adjusted = append(l.Adjusted, ReasonReasonTooLong)
		case judgesPeople(reason):
			l.Adjusted = append(l.Adjusted, ReasonPersonJudgment)
		default:
			l.Reason = &reason
		}
	}
	return l, ""
}

func judgesPeople(s string) bool {
	if personWordsEN.MatchString(s) {
		return true
	}
	for _, w := range personWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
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
