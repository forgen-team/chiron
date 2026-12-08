// Package extract implements the evidence-candidate extraction contract
// (contract chiron.extract.v1, extended with state_candidates): it builds
// the system/user prompt and validates the model reply
// on the server.
//
// The package is pure. Input is already pseudonymized and no model is
// called here — the single send entry point lives in internal/llm (S3-2).
// Quotes are validated against the pseudonymized note that was actually sent
// (see Parse); reversing pseudonyms happens after Parse, in the caller.
package extract

import (
	"errors"
	"fmt"
	"strings"
)

// ContractVersion names the prompt/response contract.
const ContractVersion = "chiron.extract.v1"

// Limits.
const (
	MaxQuoteRunes = 200 // 지시 2 [제안값]: quote 최대 200자
	MaxCandidates = 12  // 지시 7 [제안값]: 한 기록당 최대 12개
	// [추정] 문서에 상태 후보 상한이 없다. 근거 후보와 같은 상한으로 응답 폭주만 막는다.
	MaxStateCandidates = 12
	// [추정] 한 글자 인용("함")은 원문 어디에나 맞아 근거가 되지 못한다.
	MinQuoteRunes = 2
	// state_checks.level: 상태는 1~5 단계.
	StateLevelMin = 1
	StateLevelMax = 5
)

// Axis kinds (axes.kind).
const (
	AxisTrait = "trait"
	AxisState = "state"
)

// Modes (evidence.mode).
const (
	ModeSaid = "said"
	ModeDid  = "did"
)

// Evidence grades.
const (
	GradeG1 = "G1" // 행동 관찰
	GradeG2 = "G2" // 과거 사례(말)
	GradeG3 = "G3" // 가상 상황 선택(말)
	GradeG4 = "G4" // 선호(말)
	GradeG5 = "G5" // 전언
)

// Relations to existing hypotheses (지시 6).
const (
	RelationSupport    = "support"
	RelationContradict = "contradict"
	RelationNew        = "new"
)

// Polarities ("행동 근거로만", migration 015): 성향 축마다
// 강점과 주의할 점(약점·위험)을 둘 다 근거로 뽑는다. 주의할 점도 관찰된 말·행동과
// 근거 등급으로만 쓰고, 감정·성격 단정·진단명은 금지어 검사가 계속 막는다.
// [추정] relation(support/contradict/new — 기존 가설과의 관계)과 헷갈리지 않게
// 필드 이름을 polarity 로 두었다.
const (
	PolarityStrength = "strength"
	PolarityCaution  = "caution"
)

// State candidate quote kinds (state_candidates.quote_kind).
const (
	QuoteSelfReport     = "self_report"
	QuoteUserAssessment = "user_assessment"
)

// Sensitive content flags (지시 5: 건강·가족·종교·정치·성생활·노조·범죄 기록).
// [추정] 문서에는 "health" 예시만 있어 나머지 키 이름은 여기서 정했다.
const (
	SensHealth   = "health"
	SensFamily   = "family"
	SensReligion = "religion"
	SensPolitics = "politics"
	SensSexLife  = "sex_life"
	SensUnion    = "union"
	SensCriminal = "criminal_record"
	// [추정] 모르는 표시는 버리지 않고 other 로 바꿔 기본 버림 쪽에 남긴다(안전한 쪽).
	SensOther = "other"
)

// SensitiveKinds lists the flags the prompt allows, in prompt order.
var SensitiveKinds = []string{SensHealth, SensFamily, SensReligion, SensPolitics, SensSexLife, SensUnion, SensCriminal}

// Axis is one axes row as the extractor sees it.
type Axis struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// [추정] 입력 예시에는 kind 가 없지만, 상태 후보를 낼 축을 모델이 알아야 해서 보낸다.
	Kind string `json:"kind"`
	// Examples are the kinds of work behaviour that belong on the axis (U1 재현율:
	// 6축에 딱 맞지 않는 행동도 가장 가까운 축에 붙이도록). BuildPrompt fills
	// the built-in axes from AxisExamples when empty.
	Examples string `json:"examples,omitempty"`
	// Sensitive mirrors axes.sensitive (stress_signs·motivation_drivers·상태 축).
	// It is not sent to the model; Parse copies it onto candidates for the UI.
	Sensitive bool `json:"-"`
}

// AskedItem is a question or observation task prepared for this meeting.
type AskedItem struct {
	ScenarioID string `json:"scenario_id"`
	Kind       string `json:"kind"`
	AxisKey    string `json:"axis_key"`
	Text       string `json:"text"`
	Outcome    string `json:"outcome"`
}

// Hypothesis is an active hypothesis the model may support or contradict.
type Hypothesis struct {
	ID        string  `json:"id"`
	AxisKey   string  `json:"axis_key"`
	Statement string  `json:"statement"`
	Situation *string `json:"situation"`
	// Polarity: strength | caution(주의할 점). "" 이면 보내지 않는다(strength 로 본다).
	Polarity string `json:"polarity,omitempty"`
}

// Input is everything the extractor receives (입력). All text must
// already be pseudonymized.
type Input struct {
	Member           string
	Axes             []Axis
	AskedItems       []AskedItem
	ActiveHypotheses []Hypothesis
	SituationTags    []string
	Note             string
}

// ErrInvalidInput reports an Input that cannot form a prompt or be validated against.
var ErrInvalidInput = errors.New("extract: invalid input")

// Validate checks the fields BuildPrompt and Parse rely on.
func (in Input) Validate() error {
	if strings.TrimSpace(in.Member) == "" {
		return fmt.Errorf("%w: member token is empty", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Note) == "" {
		return fmt.Errorf("%w: note is empty", ErrInvalidInput)
	}
	if len(in.Axes) == 0 {
		return fmt.Errorf("%w: no axes", ErrInvalidInput)
	}
	axes := make(map[string]bool, len(in.Axes))
	for _, a := range in.Axes {
		if a.Key == "" || axes[a.Key] {
			return fmt.Errorf("%w: axis key %q empty or duplicated", ErrInvalidInput, a.Key)
		}
		if a.Kind != AxisTrait && a.Kind != AxisState {
			return fmt.Errorf("%w: axis %q kind %q", ErrInvalidInput, a.Key, a.Kind)
		}
		axes[a.Key] = true
	}
	seen := make(map[string]bool, len(in.ActiveHypotheses))
	for _, h := range in.ActiveHypotheses {
		if h.ID == "" || seen[h.ID] {
			return fmt.Errorf("%w: hypothesis id %q empty or duplicated", ErrInvalidInput, h.ID)
		}
		if !axes[h.AxisKey] {
			return fmt.Errorf("%w: hypothesis %q on unknown axis %q", ErrInvalidInput, h.ID, h.AxisKey)
		}
		seen[h.ID] = true
	}
	return nil
}
