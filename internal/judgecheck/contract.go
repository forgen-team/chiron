// Package judgecheck checks the owner's own judgments about a teammate
// ('내 판단') against approved
// evidence and pulled Slack messages: for each judgment, which quotes back it
// (supports), which go against it (contradicts), or that nothing speaks to it.
//
// Contract chiron.judgecheck.v1 (strict JSON). The model only points at
// quotes; the server checks every quote is a part of the pseudonymized text
// that was sent (the internal/extract rule), the enums, and the forbidden
// words (labels, diagnoses, emotion judgments — internal/extract's lists).
// Made-up quotes are dropped with a reason. Everything leaves through the
// single send entry point (internal/aisend). A judgment is never evidence:
// the check only finds quotes; nothing counts until the owner approves a
// candidate made from one.
package judgecheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
)

// ContractVersion names the prompt/response contract.
const ContractVersion = "chiron.judgecheck.v1"

// Limits [제안값 판단 점검].
const (
	// MaxFindings: 한 번의 응답에서 받는 인용 수(판단 12개 × 평균 2~3개).
	MaxFindings = 30
	// MaxReasonRunes: AI 가 쓴 한 줄 설명 길이. 넘으면 설명만 지운다.
	MaxReasonRunes = 120
)

// Verdicts and sources (reply enums).
const (
	VerdictSupports    = "supports"
	VerdictContradicts = "contradicts"
	SourceEvidence     = "evidence"
	SourceSlack        = "slack"
)

// Judgment is one judgment to check (texts already pseudonymized).
type Judgment struct {
	Ref       string  `json:"ref"`
	AxisKey   string  `json:"axis_key"`
	AxisLabel string  `json:"axis_label"`
	Statement string  `json:"statement"`
	Situation *string `json:"situation"`
}

// Evidence is one approved piece of evidence that may be quoted.
type Evidence struct {
	Ref     string `json:"ref"`
	AxisKey string `json:"axis_key"`
	Mode    string `json:"mode"`
	Grade   string `json:"grade"`
	Quote   string `json:"quote"`
}

// Message is one pulled Slack message that may be quoted.
type Message struct {
	Ref  string `json:"ref"`
	Text string `json:"text"`
}

// Input is the prompt input, all free text pseudonymized.
type Input struct {
	Member    string     `json:"member"`
	Judgments []Judgment `json:"judgments"`
	Evidence  []Evidence `json:"evidence"`
	Messages  []Message  `json:"messages"`
}

// ErrInvalidInput: the caller built a broken input (a bug, not a model failure).
var ErrInvalidInput = errors.New("judgecheck: invalid input")

// Validate checks refs are present and unique and there is something to check.
func (in Input) Validate() error {
	if strings.TrimSpace(in.Member) == "" || len(in.Judgments) == 0 {
		return fmt.Errorf("%w: member and at least one judgment are required", ErrInvalidInput)
	}
	seen := map[string]bool{}
	refs := []string{}
	for _, j := range in.Judgments {
		refs = append(refs, j.Ref)
	}
	for _, e := range in.Evidence {
		refs = append(refs, e.Ref)
	}
	for _, m := range in.Messages {
		refs = append(refs, m.Ref)
	}
	for _, r := range refs {
		if r == "" || seen[r] {
			return fmt.Errorf("%w: empty or repeated ref %q", ErrInvalidInput, r)
		}
		seen[r] = true
	}
	return nil
}

// DefaultSystemPrompt is the fixed instruction (Korean).
const DefaultSystemPrompt = `너는 팀장이 팀원(member)에 대해 적은 '판단'(인상·해석)을 근거와 맞춰 보는 도우미다. 계약: ` + ContractVersion + `.
판단은 사실이 아니라 확인할 가설이다. 판단을 그럴듯하게 만들거나 반박하려고 애쓰지 말고, 주어진 글에 쓰여 있는 것만 본다.
1. 각 판단(judgments)마다 evidence(승인된 근거 인용)와 messages(팀원이 업무 채널에 쓴 글)에서 그 판단을 뒷받침하는(supports) 조각과 어긋나는(contradicts) 조각을 찾는다.
2. quote 는 그 ref 의 글(evidence 는 quote, messages 는 text)에서 연속된 원문 조각을 그대로 복사한다(최대 200자). 고쳐 쓰거나 이어 붙이지 않는다.
3. 판단과 상관없는 조각은 내지 않는다. 뒷받침도 어긋남도 없으면 그 판단에 대해서는 아무것도 내지 않는다(서버가 '근거 없음'으로 표시한다).
4. reason 은 왜 뒷받침·어긋남인지 한 문장(최대 120자)으로, 쓰여 있는 말·행동만으로 쓴다. 감정·심리 상태를 추론하지 않고, 성격 유형(MBTI·DISC·Big Five 등)·진단명을 쓰지 않으며, 사람 전체를 단정하지 않는다. 쓸 말이 없으면 null.
5. 말투·단어 선택·문장 길이·이모지·문장부호에서 감정이나 상태를 읽지 않는다.
6. 출력은 JSON 하나만: {"findings":[{"judgment":"j1","verdict":"supports|contradicts","source":"evidence|slack","ref":"e1|m1","quote":"…","reason":"…|null"}]}. 다른 필드를 넣지 않는다. 최대 30개.`

// SystemPrompt is the instruction for lang (i18n.AILang by default):
// DefaultSystemPrompt for Korean; for English the reason limit doubles (the
// quote limit does not: it is copied as written) and the output rule is added.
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
	body := struct {
		Contract string `json:"contract"`
		Input
	}{Contract: ContractVersion, Input: in}
	if body.Evidence == nil {
		body.Evidence = []Evidence{}
	}
	if body.Messages == nil {
		body.Messages = []Message{}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Prompt{}, fmt.Errorf("judgecheck: encode input: %w", err)
	}
	return Prompt{System: SystemPrompt(i18n.AILang()), User: "다음 판단을 근거와 맞춰 봐 줘.\n" + string(b)}, nil
}
