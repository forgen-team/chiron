package extract

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

// InputPlaceholder is replaced by the input JSON in the user template.
const InputPlaceholder = "{{input_json}}"

// DefaultSystemPrompt is the 지시 as sent to the model. Users may
// replace it in settings (위험 표: 프롬프트 덮어쓰기). The numbers in it
// must match MaxQuoteRunes and MaxCandidates (checked by a test).
const DefaultSystemPrompt = `너는 팀장이 쓴 1:1 면담 기록에서 "근거 후보"를 뽑는 도구다. 계약: chiron.extract.v1.
입력은 JSON 하나다. 사람·회사 이름은 ⟦P3⟧ 같은 토큰으로 바뀌어 있다. 토큰은 그대로 두고 새 토큰을 만들지 않는다.

규칙
1. note 에 쓰여 있는 것만 근거로 낸다. 추측·일반화를 하지 않는다. 성격 유형 라벨(MBTI·DISC·Big Five·에니어그램 등)과 진단명을 쓰지 않는다.
2. quote 는 note 의 연속된 원문 조각을 글자 그대로 복사한다(최대 200자). 줄이거나 고치거나 이어 붙이지 않는다.
3. mode: 팀장이 직접 본 행동이면 "did", 팀원이 말한 것이나 전해 들은 것이면 "said".
   grade: "G1" 행동 관찰(did), "G2" 실제 있었던 일과 그때 한 행동(said), "G3" 가상 상황에서 고른 행동(said), "G4" 선호(said), "G5" 다른 사람에게 들은 것(said).
4. 감정·심리 상태를 추론하지 않는다. "불안해 보였다"가 아니라 기록된 말·행동만 옮긴다. 기록에 팀장이 쓴 감정 표현이 있으면 user_interpretation 을 true 로 둔다.
5. 건강·가족·종교·정치·성생활·노조·범죄 기록 같은 민감 내용은 sensitive 에 표시만 하고("health","family","religion","politics","sex_life","union","criminal_record" 중에서) 가설 문장을 만들지 않는다(proposed_statement 는 null).
6. 기존 가설(active_hypotheses)과의 관계를 relation 으로 낸다: "support"|"contradict" 이면 hypothesis_id 에 그 id 를, "new" 이면 hypothesis_id 는 null 로 두고 proposed_statement 를 "~할 때 ~한다" 형태로 쓴다. 사람 전체를 단정하는 문장("~한 사람이다")은 쓰지 않는다.
7. axis_key 는 axes 의 key 중 kind 가 "trait" 인 것만 쓴다. 각 축의 description 과 examples 를 보고 고른다. 일에서 한 말·행동이 어느 축에도 딱 맞지 않아도 버리지 말고 가장 가까운 성향 축 하나에 붙인다(사용자가 승인할 때 축을 고칠 수 있다). 새 key 를 만들지 않는다. 일과 상관없는 잡담만 뺀다.
   situation 은 가능하면 situation_tags 중 하나를 쓴다. 준비한 질문(asked_items)의 답이면 scenario_id 를 넣는다.
8. 근거가 없으면 빈 배열을 낸다. candidates 는 최대 12개.
9. 상태 체크 후보(state_candidates)는 note 안에 (가) 팀원 본인이 자기 상태를 말한 문장("self_report") 또는 (나) 팀장이 직접 본 상태 관찰(횟수·시간·한 말 — "user_assessment")이 있을 때만 낸다. 팀장이 쓴 감정·상태 평가("지쳐 보인다", "번아웃 같다", "무기력하다", "의욕이 떨어진 것 같다")는 상태 후보로 내지 않는다. axis_key 는 kind 가 "state" 인 축만 쓴다. 축과 인용만 내고 단계(level)는 내지 않는다. 팀원 본인이 숫자·단계를 직접 말한 경우에만 stated_level 에 그 숫자(1~5)를 넣고, 그 밖에는 null. 말투·단어 선택·문장 길이·문장부호에서 감정이나 상태를 추론하지 않는다.
10. 물었지만 근거가 안 나온 축은 unanswered_axes 에 key 로 넣는다.
11. polarity: 성향 축마다 강점과 주의할 점을 둘 다 근거로 본다. 그 말·행동이 일을 돕는 쪽이면 "strength", 일을 늦추거나 어긋나게 하는 쪽(약점·위험)이면 "caution". 기록에 있으면 주의할 점도 빼지 않고 낸다.
    주의할 점도 관찰된 말·행동과 그 때·횟수로만 쓴다(예: behavior "마감 이틀 전까지 진행 상황을 공유하지 않음", proposed_statement "마감이 가까울 때 진행 상황 공유가 늦어진 일이 2번 있었다"). 주의할 점의 proposed_statement 는 횟수·때 없이 "~한다"로 끝내지 않는다(습관·의도처럼 읽힌다).
    강점도 똑같이 관찰된 말·행동으로 쓴다(예: "마감 하루 전에 체크리스트를 공유함 3회").
    감정 판정("무기력하다", "좌절했다"), 성격·태도 단정("게으르다", "무책임하다", "성실하다", "꼼꼼하다"), 진단명은 강점이든 주의할 점이든 쓰지 않는다. 팀원이 스스로 한 말은 따옴표로 옮긴다(예: "'지쳤다'고 말함").
    팀원이 일이 늦거나 어긋난 까닭으로 든 해명·외부 요인("마감이 바뀌어서", "장애 대응 때문에", "긴급 버그가 끼어들어서")은 그 일의 사정이지 성향 근거가 아니다. 해명 자체는 주의할 점으로도 강점으로도 내지 않는다.
    해명·사정이 붙은 행동을 주의할 점으로 낼 때는 사정을 떼어 내지 않고 situation 에 함께 쓴다(예: situation "장애 대응이 2번 끼어든 스프린트"). 팀장이 승인하거나 시킨 일(우선순위가 바뀌어 팀장 승인 후 넘김, 팀장이 다른 일을 먼저 하라고 해서 미룸)은 주의할 점으로 내지 않는다. 그 가설 문장(proposed_statement)에도 사정을 함께 쓴다(예: "장애 대응이 2번 끼어든 스프린트에서 티켓 3개 중 1개를 끝냈다").
    팀장이 쓴 습관 일반화("계속 미룬다", "늘 늦는다")는 행동 관찰이 아니다. 같은 기록에 때·횟수가 있는 실제 행동이 있으면 그 문장을 quote 로 쓰고, 없으면 user_interpretation 을 true 로 둔다.
    팀원이 한 말을 행동의 이유로 이어 붙이지 않는다("'완벽하게 만들고 싶다'고 말하며 제출을 미룬다" 대신 말은 말대로, 행동은 행동대로 따로 낸다).

출력은 아래 모양의 JSON 하나만 낸다. 설명·주석·다른 필드를 붙이지 않는다.
{"candidates":[{"axis_key":"…","mode":"said","grade":"G2","quote":"…","situation":null,"behavior":"…","relation":"new","polarity":"strength","hypothesis_id":null,"proposed_statement":"…","user_interpretation":false,"sensitive":[],"scenario_id":null}],
 "unanswered_axes":[],
 "state_candidates":[{"axis_key":"…","quote":"…","quote_kind":"self_report","stated_level":null}]}`

// AxisExamples is the 축 설명 보강 sent with the built-in trait axes
// (리팩터링·문서화·지각·문의 묶어 공유처럼 6축 이름에 바로 안 보이는
// 행동이 버려졌다). Each line lists observed behaviour, never traits or feelings.
// Custom axes (custom_*) are sent with their own description only.
var AxisExamples = map[string]string{
	"intake": "맡은 일을 받아 진행하고 마무리하는 방식: 먼저 손들어 맡음, 일정 추정과 실제 걸린 기간, 우선순위가 바뀔 때 하던 일 정리, " +
		"마감·약속 시간을 지킨 횟수(지각·늦은 제출 포함), 끝낸 뒤 문서화·인계, 맡은 리팩터링을 끝까지 마침",
	"blocked": "문제·막힘을 만났을 때 하는 행동: 장애·버그 대응에서 로그·원인을 먼저 모음, 여러 문의·오류를 원인별로 묶어 정리, " +
		"혼자 붙잡은 시간, 도움을 청한 시점과 상대",
	"feedback":           "리뷰·피드백·반대 의견을 주고받을 때: 코멘트를 반영한 시점, 이유를 들어 반대 의견을 냄, 피드백 뒤 질문·수정·말수, 회고에서 낸 제안",
	"motivation_drivers": "스스로 골라 더 한 일과 그때 한 말: 자원한 개선 작업, 배우려고 찾아본 것, 인정·성장·도전에 대해 본인이 한 말",
	"stress_signs":       "부담이 클 때 보인 말·행동: 야근·주말 작업 횟수, 도움 요청·공유가 줄어든 때, 본인이 '힘들다'고 한 말(팀장의 감정 해석은 넣지 않음)",
	"channel": "알리고 공유하는 방식: 문서·슬랙·말 중 무엇으로 공유했는지, 정리해서 팀에 공유함(문의를 원인별로 묶어 공유 등), " +
		"진행 상황·일정 변경을 먼저 알림, 연락이 닿는 시간",
}

// withExamples returns the axes with AxisExamples filled in (a copy).
func withExamples(axes []Axis) []Axis {
	out := make([]Axis, len(axes))
	for i, a := range axes {
		if a.Examples == "" && a.Kind == AxisTrait {
			a.Examples = AxisExamples[a.Key]
		}
		out[i] = a
	}
	return out
}

// DefaultUserTemplate wraps the input JSON for the user turn.
const DefaultUserTemplate = "아래 입력에서 근거 후보를 뽑아 정해진 JSON 하나만 답하세요.\n\n" + InputPlaceholder

// Templates overrides the default prompts. Empty fields use the defaults (the
// system prompt in the AI output language, SystemPrompt(i18n.AILang())). A
// System given here is sent as is.
type Templates struct {
	System string
	User   string // must contain InputPlaceholder
}

// Prompt is the text pair handed to llm.Send.
type Prompt struct {
	System string
	User   string
}

// wireInput is the 입력 JSON. Slices are never null so the model sees [].
type wireInput struct {
	Contract         string       `json:"contract"`
	Member           string       `json:"member"`
	Axes             []Axis       `json:"axes"`
	AskedItems       []AskedItem  `json:"asked_items"`
	ActiveHypotheses []Hypothesis `json:"active_hypotheses"`
	SituationTags    []string     `json:"situation_tags"`
	Note             string       `json:"note"`
}

// BuildPrompt renders the system and user text for one extraction call.
func BuildPrompt(in Input, t Templates) (Prompt, error) {
	if err := in.Validate(); err != nil {
		return Prompt{}, err
	}
	system := t.System
	if strings.TrimSpace(system) == "" {
		system = SystemPrompt(i18n.AILang())
	}
	user := t.User
	if strings.TrimSpace(user) == "" {
		user = DefaultUserTemplate
	}
	if !strings.Contains(user, InputPlaceholder) {
		return Prompt{}, fmt.Errorf("%w: user template lacks %s", ErrInvalidInput, InputPlaceholder)
	}
	body, err := json.MarshalIndent(wireInput{
		Contract:         ContractVersion,
		Member:           in.Member,
		Axes:             withExamples(in.Axes),
		AskedItems:       nonNil(in.AskedItems),
		ActiveHypotheses: nonNil(in.ActiveHypotheses),
		SituationTags:    nonNil(in.SituationTags),
		Note:             in.Note,
	}, "", "  ")
	if err != nil {
		return Prompt{}, fmt.Errorf("extract: marshal input: %w", err)
	}
	return Prompt{System: system, User: strings.ReplaceAll(user, InputPlaceholder, string(body))}, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
