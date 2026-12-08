// Package portrait keeps 성향 표현 (v5 ②): how to work with one teammate —
// label chips with a behaviour line, 대하는 법 (works / avoid), 피드백 주는 법
// and 밀어줄 방향. chiron is the owner's preparation tool: nothing here is
// shown to the teammate.
//
// A draft is made from the owner's approved evidence only (never candidates,
// excluded or sensitive evidence, or a caution waiting for its explanation to
// be checked). With AI it goes through the single send entry point
// (internal/aisend: pseudonymized, held on unknown names, logged). Every item
// the model writes must cite evidence refs it was sent; texts are restored
// and checked against the extraction boundary (no emotion, personality
// judgment, label or diagnosis). Without AI the rule-based draft lists the
// axes' hypotheses with their supporting evidence.
//
// What the owner writes or changes is origin "lead" and '다시 만들기' never
// overwrites it. Confidence and evidence counts are not stored: they are
// read from the trait axes each time (a label's confidence is its axis').
package portrait

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// ContractVersion names the prompt/response contract. v2: every
// judgment carries why (the observed behaviour) and all the evidence refs that
// show it, and each axis gets a summary written from all of its evidence.
const ContractVersion = store.PortraitContract

// Limits [제안값].
const (
	// MaxEvidence: 한 번에 보내는 근거 수(최근 관찰부터). 판단마다 같은 행동의 근거를 모두 묶어 세도록 넉넉히.
	MaxEvidence = 80
	MaxLabels   = 3
	MaxWorks    = 4
	MaxAvoid    = 3
	// MaxRefs: 라벨·메모·밀어줄 방향이 적을 수 있는 근거 수.
	MaxRefs = 3
	// MaxWhyRefs: 왜가 붙는 판단(대하는 법·6축 요약·피드백 칩·밀어줄 방향)이 적을 수 있는 근거 수 — 같은 행동이 보인 근거 전부.
	MaxWhyRefs = 12
	// 글자 수(한글 기준, 영어는 extract.OverLength 가 두 배로 본다).
	MaxLabelRunes = 20
	MaxItemRunes  = 80
	MaxLineRunes  = 80
	MaxNoteRunes  = 80
	MaxTitleRunes = 30
	MaxBodyRunes  = 100
	// MaxWhyRunes: 왜(관찰된 행동 한 구절).
	MaxWhyRunes   = 40
	MaxTraitRunes = 80
)

// Feedback choices (member_portraits.fb_*). "" = not known.
const (
	WherePublic   = "public"
	WherePrivate  = "private"
	HowDirect     = "direct"
	HowQuestion   = "question"
	MediumWritten = "written"
	MediumSpoken  = "spoken"
)

// ValidChoice reports a known value of one feedback choice ("" is valid: 모름).
func ValidChoice(field, v string) bool {
	if v == "" {
		return true
	}
	switch field {
	case "where":
		return v == WherePublic || v == WherePrivate
	case "how":
		return v == HowDirect || v == HowQuestion
	case "medium":
		return v == MediumWritten || v == MediumSpoken
	}
	return false
}

// AxisIn is one trait axis as sent: its key, label, confidence word and the
// active hypotheses (pseudonymized).
type AxisIn struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Confidence string   `json:"confidence"`
	Strengths  []string `json:"strengths"`
	Cautions   []string `json:"cautions"`
}

// EvidenceIn is one approved evidence the model may cite (texts pseudonymized).
type EvidenceIn struct {
	Ref        string `json:"ref"`
	Axis       string `json:"axis"`
	Mode       string `json:"mode"`
	Grade      string `json:"grade"`
	Polarity   string `json:"polarity"`
	ObservedOn string `json:"observed_on"`
	Situation  string `json:"situation"`
	Behavior   string `json:"behavior"`
	Quote      string `json:"quote"`
}

// Input is the prompt input.
type Input struct {
	Member   string       `json:"member"`
	Axes     []AxisIn     `json:"axes"`
	Evidence []EvidenceIn `json:"evidence"`
}

// ErrInvalidInput: the caller built a broken input (a bug, not a model failure).
var ErrInvalidInput = errors.New("portrait: invalid input")

// Validate checks the member, the refs (present, unique, on a sent axis) and that there is evidence.
func (in Input) Validate() error {
	if strings.TrimSpace(in.Member) == "" || len(in.Axes) == 0 || len(in.Evidence) == 0 {
		return fmt.Errorf("%w: member, axes and at least one evidence are required", ErrInvalidInput)
	}
	axes := map[string]bool{}
	for _, a := range in.Axes {
		axes[a.Key] = true
	}
	seen := map[string]bool{}
	for _, e := range in.Evidence {
		if e.Ref == "" || seen[e.Ref] || !axes[e.Axis] {
			return fmt.Errorf("%w: empty, repeated or off-axis ref %q", ErrInvalidInput, e.Ref)
		}
		seen[e.Ref] = true
	}
	return nil
}

// DefaultSystemPrompt is the fixed instruction (Korean).
const DefaultSystemPrompt = `너는 팀장이 팀원(member) 한 사람을 어떻게 대하면 좋을지 정리하는 도우미다. 계약: ` + ContractVersion + `.
팀장만 보는 준비 메모다. 사람을 평가하거나 점수를 매기지 않고, 다른 팀원과 비교하지 않는다.
1. 주어진 evidence(팀장이 승인한 근거)와 axes 의 가설에 있는 것만 쓴다. 근거에 없는 사실·숫자·사람·날짜를 지어내지 않는다.
2. labels: 이 사람을 한눈에 알아볼 짧은 행동 라벨 2~3개(각 최대 20자). 예: "막히면 혼자 오래 붙잡음", "피드백은 글로 바로". axis 는 그 라벨의 성향 key 이고, 그 축에 근거가 있어야 한다. 축마다 하나만.
3. line: labels 를 풀어 쓴 행동 문장 한 줄(최대 80자).
4. why 와 evidence(판단의 이유): 판단마다 why 에 그 판단을 이끈 관찰된 행동을 한 구절(최대 40자)로 쓴다. "~한 일" 꼴, 예: "진행 전 확인을 먼저 요청한 일". evidence 에는 그 행동이 보인 근거 ref 를 빠짐없이 모두(최대 12개) 적는다 — 서버가 그 수를 "N번"으로 센다. 다른 행동의 근거를 섞지 않는다. 근거 하나로 결론 내지 않는다: 같은 행동이 여러 번 보인 것을 판단으로 쓰고, 문장에 횟수를 쓰지 않는다.
5. traits: 근거가 있는 성향 축마다 하나. text 는 그 축 근거 전체를 보고 쓴 요약 한 문장(최대 80자) — 가장 자주 보인 행동을 말한다. why·evidence 는 4번 규칙.
6. works(잘 맞는 것, 최대 4개)·avoid(피할 것, 최대 3개): 팀장이 할 수 있는 구체적 행동 한 문장(최대 80자). 예: "진행을 같이 짚는 질문으로 막힌 곳을 찾기". 항목마다 axis, why, evidence(4번 규칙)를 적는다. 근거 없는 항목은 서버가 버린다.
7. feedback: 피드백 주는 법. where 는 {"value":"public(공개)|private(1:1)","why","evidence"}, how 는 {"value":"direct(직설)|question(질문형)",…}, medium 은 {"value":"written(글)|spoken(말)",…}. why·evidence 는 4번 규칙. 근거로 알 수 없으면 그 칸은 null. note 는 한 줄 메모(최대 80자) 또는 null, evidence 에 note 의 근거 ref 1~3개.
8. push: 밀어줄 방향. title(최대 30자)·body(최대 100자). why·evidence 는 4번 규칙. 근거가 없으면 push 는 null.
9. 감정·심리 상태를 추론하지 않고, 성격을 단정하지 않으며(게으르다·성실하다·꼼꼼하다 같은 말 금지), 성격 유형(MBTI·DISC·Big Five 등)·진단명을 쓰지 않는다. 사람 전체가 아니라 행동을 말한다.
10. 말투·단어 선택·이모지·문장부호에서 감정이나 상태를 읽지 않는다.
11. 출력은 JSON 하나만: {"labels":[{"axis":"…","text":"…"}],"line":"…","traits":[{"axis":"…","text":"…","why":"…","evidence":["e1","e4","e7"]}],"works":[{"axis":"…","text":"…","why":"…","evidence":["e1","e4","e7"]}],"avoid":[…],"feedback":{"where":{"value":"…","why":"…","evidence":["e2","e5","e9"]}|null,"how":{…}|null,"medium":{…}|null,"note":"…|null","evidence":["e2"]},"push":{"title":"…","body":"…","why":"…","evidence":["e3","e6","e8"]}|null}. 다른 필드를 넣지 않는다.`

// enExamples swap the Korean example words for English output.
var enExamples = []string{
	`예: "막히면 혼자 오래 붙잡음", "피드백은 글로 바로".`, `예: "Holds on alone when stuck", "Wants written feedback, fast".`,
	`예: "진행을 같이 짚는 질문으로 막힌 곳을 찾기".`, `예: "Find where they're stuck by walking through progress together".`,
	`예: "진행 전 확인을 먼저 요청한 일".`, `예: "Asked to confirm before going ahead".`,
	`(게으르다·성실하다·꼼꼼하다 같은 말 금지)`, `(lazy·diligent·meticulous 같은 말 금지)`,
}

// SystemPrompt is the instruction for lang (i18n.AILang by default).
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
		return Prompt{}, fmt.Errorf("portrait: encode input: %w", err)
	}
	return Prompt{System: SystemPrompt(i18n.AILang()), User: "다음 근거로 이 사람을 대하는 법을 정리해 줘.\n" + string(b)}, nil
}

// Violation is why a written text may not stay ("" when it may): the
// extraction boundary (internal/extract), the same as feedback drafts.
func Violation(s string) string {
	if why := extract.AgentTextViolation(s); why != "" {
		return why
	}
	if extract.HasLabelOrDiagnosis(s) {
		return "forbidden"
	}
	return ""
}

// overLength is extract.OverLength (English gets twice the characters).
func overLength(s string, max int) bool { return extract.OverLength(s, max) }
