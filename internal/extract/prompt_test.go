package extract

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

func TestBuildPromptDefault(t *testing.T) {
	p, err := BuildPrompt(testInput(), Templates{})
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	if p.System != SystemPrompt(i18n.AILang()) {
		t.Fatal("default system prompt not used")
	}
	body := strings.TrimPrefix(p.User, strings.ReplaceAll(DefaultUserTemplate, InputPlaceholder, ""))
	var got wireInput
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("user text is not the input JSON: %v\n%s", err, p.User)
	}
	if got.Contract != ContractVersion || got.Member != "⟦P3⟧" || got.Note != testNote {
		t.Fatalf("input = %+v", got)
	}
	if len(got.Axes) != 5 || got.Axes[3].Kind != AxisState || len(got.ActiveHypotheses) != 2 {
		t.Fatalf("axes/hypotheses = %+v", got)
	}
	if strings.Contains(p.User, `"Sensitive"`) || strings.Contains(p.User, `"sensitive"`) {
		t.Fatal("axis sensitive flag must not be sent")
	}
}

func TestBuildPromptEmptyListsAreArrays(t *testing.T) {
	in := testInput()
	in.AskedItems, in.ActiveHypotheses, in.SituationTags = nil, nil, nil
	p, err := BuildPrompt(in, Templates{})
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	for _, key := range []string{`"asked_items": []`, `"active_hypotheses": []`, `"situation_tags": []`} {
		if !strings.Contains(p.User, key) {
			t.Fatalf("missing %s in %s", key, p.User)
		}
	}
}

func TestBuildPromptOverride(t *testing.T) {
	p, err := BuildPrompt(testInput(), Templates{System: "내 지시", User: "입력:\n" + InputPlaceholder + "\n끝"})
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	if p.System != "내 지시" || !strings.HasPrefix(p.User, "입력:\n{") || !strings.HasSuffix(p.User, "}\n끝") {
		t.Fatalf("prompt = %+v", p)
	}
	if _, err := BuildPrompt(testInput(), Templates{User: "자리표시 없음"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing placeholder err = %v", err)
	}
}

func TestBuildPromptInvalidInput(t *testing.T) {
	cases := map[string]func(*Input){
		"빈 기록":      func(in *Input) { in.Note = "\n " },
		"빈 팀원 토큰":   func(in *Input) { in.Member = "" },
		"축 없음":      func(in *Input) { in.Axes = nil },
		"축 중복":      func(in *Input) { in.Axes = append(in.Axes, in.Axes[0]) },
		"축 종류 없음":   func(in *Input) { in.Axes[0].Kind = "" },
		"가설 id 중복":  func(in *Input) { in.ActiveHypotheses[1].ID = "h_12" },
		"모르는 축의 가설": func(in *Input) { in.ActiveHypotheses[0].AxisKey = "nope" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := testInput()
			mutate(&in)
			if _, err := BuildPrompt(in, Templates{}); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// TestSystemPromptMatchesLimits keeps the literal numbers in the prompt in
// sync with the constants the server enforces.
func TestSystemPromptMatchesLimits(t *testing.T) {
	for _, want := range []string{
		"최대 " + strconv.Itoa(MaxQuoteRunes) + "자",
		"최대 " + strconv.Itoa(MaxCandidates) + "개",
		ContractVersion,
		"(1~" + strconv.Itoa(StateLevelMax) + ")",
	} {
		if !strings.Contains(DefaultSystemPrompt, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	for _, k := range SensitiveKinds {
		if !strings.Contains(DefaultSystemPrompt, `"`+k+`"`) {
			t.Errorf("system prompt lacks sensitive kind %q", k)
		}
	}
}

// 6축 밖 행동은 가장 가까운 축에, 팀장 감정 평가는 상태 후보에서 빼고,
// 해명·외부 요인은 주의할 점이 아니라고 프롬프트가 말한다. 기본 축에는 축 설명 보강(examples)이 간다.
func TestSystemPromptRecallAndBalanceRules(t *testing.T) {
	for _, want := range []string{"가장 가까운 성향 축 하나에 붙인다", "새 key 를 만들지 않는다",
		"상태 후보로 내지 않는다", "해명·외부 요인", "행동의 이유로 이어 붙이지 않는다"} {
		if !strings.Contains(DefaultSystemPrompt, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	in := testInput()
	in.Axes = append(in.Axes, Axis{Key: "custom_x", Label: "내 축", Description: "직접 만든 축", Kind: AxisTrait})
	p, err := BuildPrompt(in, Templates{})
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimPrefix(p.User, strings.ReplaceAll(DefaultUserTemplate, InputPlaceholder, ""))
	var got wireInput
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	for _, a := range got.Axes {
		want := ""
		if a.Kind == AxisTrait {
			want = AxisExamples[a.Key]
		}
		if a.Examples != want {
			t.Errorf("axis %s examples = %q, want %q", a.Key, a.Examples, want)
		}
	}
	if in.Axes[0].Examples != "" {
		t.Error("BuildPrompt changed the caller's axes")
	}
	for _, k := range []string{"intake", "blocked", "feedback", "motivation_drivers", "stress_signs", "channel"} {
		ex := AxisExamples[k]
		if ex == "" {
			t.Errorf("built-in axis %s has no examples", k)
		}
		if r := aiTextViolation(ex); r != "" && k != "stress_signs" {
			t.Errorf("axis %s examples carry a judgment (%s): %q", k, r, ex)
		}
	}
}

// 가짜 응답: 6축 이름에 바로 안 보이는 행동(리팩터링 마침·지각·문의 묶어 공유)을
// 모델이 가장 가까운 축에 붙여 내면 그대로 후보가 되고, 새로 만든 축 key 는 여전히 버린다.
func TestOutOfAxisBehaviourOnClosestAxis(t *testing.T) {
	in := testInput()
	in.Axes = append(in.Axes,
		Axis{Key: "intake", Label: "일 받는 방식", Description: "새 일을 받을 때", Kind: AxisTrait},
		Axis{Key: "channel", Label: "소통 채널", Description: "어디로 연락받기를 바라는지", Kind: AxisTrait})
	in.Note = "결제 모듈 리팩터링을 끝내고 문서로 정리했다. 이번 달 회의에 3번 늦었다.\nCX 문의 20건을 원인 2개로 묶어 채널에 공유했다."
	mk := func(axis, quote, behavior, pol string) map[string]any {
		return map[string]any{"axis_key": axis, "mode": "did", "grade": "G1", "quote": quote, "situation": nil, "behavior": behavior,
			"relation": "new", "polarity": pol, "hypothesis_id": nil, "proposed_statement": nil, "user_interpretation": false, "sensitive": []string{}, "scenario_id": nil}
	}
	r := reply(t, []map[string]any{
		mk("intake", "결제 모듈 리팩터링을 끝내고 문서로 정리했다", "리팩터링을 마치고 문서로 정리함", "strength"),
		mk("intake", "이번 달 회의에 3번 늦었다", "회의에 늦음 3회", "caution"),
		mk("channel", "CX 문의 20건을 원인 2개로 묶어 채널에 공유했다", "문의 20건을 원인 2개로 묶어 공유함", "strength"),
		mk("work_habits", "이번 달 회의에 3번 늦었다", "회의에 늦음 3회", "caution"),
	}, nil)
	res, err := Parse(r, sent(t, in), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 3 {
		t.Fatalf("closest-axis candidates dropped: %+v rejected %+v", res.Candidates, res.Rejected)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Reason != ReasonUnknownAxis {
		t.Fatalf("invented axis key kept: %+v", res.Rejected)
	}
}
