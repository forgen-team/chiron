// Package feedbackdraft writes SBI (상황·행동·영향) feedback drafts for one
// teammate from the owner's approved evidence only (피드백 글 도우미). chiron is the owner's preparation tool: a draft is for the
// owner to copy or put into a meeting record — nothing is shown to the teammate.
//
// Strength feedback reads evidence marked strength, improvement feedback
// evidence marked caution (polarity, 015). Every item carries the evidence it
// came from; an item without approved evidence is never made.
//
// Contract chiron.feedbackdraft.v1 (strict JSON). The model gets the
// pseudonymized evidence under short refs (e1, e2 …) and answers items that
// name those refs and quote one of them. The server keeps an item only when
// every ref is one it sent (that member's approved evidence of that polarity),
// the quote is a part of a cited evidence text as sent, and the situation and
// behaviour carry no emotion, personality or diagnosis words
// (internal/extract's boundary); an impact with such words is cleared. Everything
// leaves through the single send entry point (internal/aisend). With AI off or
// failing, a rule-based draft is made from the evidence's own situation and
// behaviour, the impact left blank for the owner.
package feedbackdraft

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
)

// ContractVersion names the prompt/response contract.
const ContractVersion = "chiron.feedbackdraft.v1"

// Kinds of feedback (request) and the evidence polarity each reads.
const (
	KindStrength = "strength" // 강점 피드백 ← 강점 근거
	KindImprove  = "improve"  // 개선 피드백 ← 주의할 점 근거
)

// ValidKind reports a known kind.
func ValidKind(k string) bool { return k == KindStrength || k == KindImprove }

// Limits [제안값].
const (
	// MaxEvidence: 한 번에 보내는 근거 수(최근 관찰부터).
	MaxEvidence = 12
	// MaxItems: 초안 한 벌의 SBI 묶음 수(면담에서 다 말할 수 있는 만큼).
	MaxItems = 5
	// MaxSentenceRunes: 상황·행동·영향 한 문장 길이.
	MaxSentenceRunes = 160
)

// Evidence is one approved evidence the model may cite (texts pseudonymized).
type Evidence struct {
	Ref        string `json:"ref"`
	AxisLabel  string `json:"axis_label"`
	Mode       string `json:"mode"`
	Grade      string `json:"grade"`
	ObservedOn string `json:"observed_on"`
	Situation  string `json:"situation"`
	Behavior   string `json:"behavior"`
	Quote      string `json:"quote"`
}

// Input is the prompt input, all free text pseudonymized.
type Input struct {
	Member   string     `json:"member"`
	Kind     string     `json:"kind"`
	Evidence []Evidence `json:"evidence"`
}

// ErrInvalidInput: the caller built a broken input (a bug, not a model failure).
var ErrInvalidInput = errors.New("feedbackdraft: invalid input")

// Validate checks the kind, the refs (present, unique) and that there is evidence.
func (in Input) Validate() error {
	if strings.TrimSpace(in.Member) == "" || !ValidKind(in.Kind) || len(in.Evidence) == 0 {
		return fmt.Errorf("%w: member, kind and at least one evidence are required", ErrInvalidInput)
	}
	seen := map[string]bool{}
	for _, e := range in.Evidence {
		if e.Ref == "" || seen[e.Ref] {
			return fmt.Errorf("%w: empty or repeated ref %q", ErrInvalidInput, e.Ref)
		}
		seen[e.Ref] = true
	}
	return nil
}

// DefaultSystemPrompt is the fixed instruction (Korean).
const DefaultSystemPrompt = `너는 팀장이 팀원(member)과 면담에서 할 피드백의 초안을 SBI(상황·행동·영향) 틀로 쓰는 도우미다. 계약: ` + ContractVersion + `.
kind 가 strength 면 잘한 행동을 알아주는 강점 피드백, improve 면 바꾸면 좋을 행동을 말하는 개선 피드백이다.
1. 주어진 evidence(팀장이 승인한 근거)에 쓰여 있는 것만 쓴다. 근거에 없는 사실·숫자·사람·날짜를 지어내지 않는다.
2. 항목마다 evidence 에 근거의 ref 를 1개 이상(최대 3개) 적는다. 근거 없이 쓴 항목은 서버가 버린다.
3. quote 는 인용한 근거 중 하나의 quote 에서 연속된 원문 조각을 그대로 복사한다(2~200자). 고쳐 쓰거나 이어 붙이지 않는다.
4. situation 은 언제·어떤 일에서였는지, behavior 는 관찰된 말·행동을 한 문장(최대 160자)으로 쓴다. impact 는 그 행동이 일·팀에 준 영향을 근거에 쓰여 있을 때만 한 문장으로 쓰고, 없으면 null.
5. 감정·심리 상태를 추론하지 않고, 성격을 단정하지 않으며(게으르다·성실하다·꼼꼼하다 같은 말 금지), 성격 유형(MBTI·DISC·Big Five 등)·진단명을 쓰지 않는다. 사람 전체가 아니라 행동을 말한다.
6. 말투·단어 선택·이모지·문장부호에서 감정이나 상태를 읽지 않는다.
7. 출력은 JSON 하나만: {"items":[{"evidence":["e1"],"situation":"…","behavior":"…","impact":"…|null","quote":"…"}]}. 다른 필드를 넣지 않는다. 최대 5개.`

// enExamples swap the Korean example words and the sentence limit for English output.
var enExamples = append([]string{
	`(게으르다·성실하다·꼼꼼하다 같은 말 금지)`, `(lazy·diligent·meticulous 같은 말 금지)`,
}, extract.LimitPair(MaxSentenceRunes)...)

// SystemPrompt is the instruction for lang (i18n.AILang by default):
// DefaultSystemPrompt for Korean, English examples and output rule otherwise.
func SystemPrompt(lang string) string {
	return i18n.AIPrompt(lang, DefaultSystemPrompt, enExamples...)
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
	b, err := json.Marshal(body)
	if err != nil {
		return Prompt{}, fmt.Errorf("feedbackdraft: encode input: %w", err)
	}
	return Prompt{System: SystemPrompt(i18n.AILang()), User: "다음 근거로 피드백 초안을 써 줘.\n" + string(b)}, nil
}
