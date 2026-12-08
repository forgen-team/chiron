package extract

import (
	"strings"
	"testing"
)

// "행동 근거로만": 후보마다 강점(strength)·주의할 점(caution).
func TestCandidatePolarity(t *testing.T) {
	cases := []struct {
		name   string
		over   map[string]any
		want   string
		adjust bool
	}{
		{"주의할 점", map[string]any{"polarity": "caution"}, PolarityCaution, false},
		{"강점", map[string]any{"polarity": "strength"}, PolarityStrength, false},
		{"대소문자", map[string]any{"polarity": "Caution"}, PolarityCaution, false},
		{"없으면 강점(옛 프롬프트)", map[string]any{"polarity": drop}, PolarityStrength, false},
		{"null 이면 강점", map[string]any{"polarity": nil}, PolarityStrength, false},
		{"모르는 값은 강점 + 표시", map[string]any{"polarity": "risk"}, PolarityStrength, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, []map[string]any{cand(tc.over)}, nil))
			if len(res.Candidates) != 1 {
				t.Fatalf("candidates = %+v rejected = %+v", res.Candidates, res.Rejected)
			}
			c := res.Candidates[0]
			if c.Polarity != tc.want {
				t.Fatalf("polarity = %q, want %q", c.Polarity, tc.want)
			}
			if got := hasAdjust(c.Adjusted, "polarity", ReasonBadPolarity); got != tc.adjust {
				t.Fatalf("adjusted = %+v", c.Adjusted)
			}
		})
	}
}

// 필드가 없으면 지지하는 가설의 구분을 따른다(주의할 점 가설을 지지하는 근거는 주의할 점).
func TestCandidatePolarityFollowsSupportedHypothesis(t *testing.T) {
	in := testInput()
	in.ActiveHypotheses[0].Polarity = PolarityCaution
	r := reply(t, []map[string]any{cand(map[string]any{"polarity": drop, "relation": "support"})}, nil)
	res, err := Parse(r, sent(t, in), in)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].Polarity != PolarityCaution {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	// 반대(contradict)면 가설 구분을 따르지 않는다.
	r = reply(t, []map[string]any{cand(map[string]any{"polarity": drop})}, nil)
	res, _ = Parse(r, sent(t, in), in)
	if res.Candidates[0].Polarity != PolarityStrength {
		t.Fatalf("contradict polarity = %q", res.Candidates[0].Polarity)
	}
}

// 주의할 점 후보의 행동 서술·가설 문장(횟수가 있는)은 금지어 검사를 지나 그대로 남는다.
func TestCautionBehaviorKept(t *testing.T) {
	res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{
		"polarity": "caution", "relation": "new", "hypothesis_id": nil,
		"behavior":           "마감 이틀 전까지 진행 상황을 공유하지 않음 2회",
		"proposed_statement": "마감이 가까울 때 진행 상황 공유가 늦어진 일이 2번 있었다",
	})}, nil))
	c := res.Candidates[0]
	if c.Polarity != PolarityCaution || c.Behavior == "" || c.ProposedStatement == "" || len(c.Adjusted) != 0 {
		t.Fatalf("candidate = %+v", c)
	}
}

// 경계 사례 표: 행동 서술 허용 / 감정 판정·성격 단정·진단명·라벨 금지.
func TestForbiddenBoundary(t *testing.T) {
	cases := []struct {
		text string
		want Reason
	}{
		// 관찰된 행동(주의할 점 쪽) — 통과
		{"마감 이틀 전까지 공유하지 않음 2회", ""},
		{"리뷰 요청에 3일 동안 답하지 않음", ""},
		{"기한을 두 번 넘기고 미리 알리지 않음", ""},
		{"회의에서 반대 의견이 나오자 발언을 멈춤", ""},
		{"막히면 묻기를 미룬다", ""},
		{"예민한 고객 건을 맡았을 때 보고를 늦춤", ""},
		{"같은 질문을 세 번 다시 함", ""},
		// 팀원이 한 말을 옮김 — 통과
		{"'지쳤다'고 말함", ""},
		{"요즘 힘들다고 말함", ""},
		{"\"좌절했다\"고 이야기함", ""},
		// 감정 판정 — 막음
		{"무기력하다", ReasonEmotionJudgment},
		{"좌절해서 일을 미룬다", ReasonEmotionJudgment},
		{"불안해 보였다", ReasonEmotionJudgment},
		{"리뷰를 받으면 위축된다", ReasonEmotionJudgment},
		{"예민하게 반응한다", ReasonEmotionJudgment},
		{"무기력하다고 판단함", ReasonEmotionJudgment},
		// 성격·태도 단정 — 막음
		{"게으르다", ReasonTraitJudgment},
		{"무책임하게 일을 넘긴다", ReasonTraitJudgment},
		{"회의에서 소극적이다", ReasonTraitJudgment},
		{"불성실한 태도", ReasonTraitJudgment},
		// 강점도 행동 서술로만 — 긍정 성격 단정도 막고, 관찰된 행동은 통과
		{"마감 하루 전에 체크리스트를 공유함 3회", ""},
		{"리뷰 요청에 당일 답함 5회 중 5회", ""},
		{"긍정적인 피드백을 먼저 말하고 수정점을 적음", ""},
		{"성실하다", ReasonTraitJudgment},
		{"꼼꼼하게 일한다", ReasonTraitJudgment},
		{"책임감 있다", ReasonTraitJudgment},
		{"회의에서 적극적이다", ReasonTraitJudgment},
		{"주도적으로 일하는 편", ReasonTraitJudgment},
		// 사람 전체 단정 — 막음
		{"일을 대충 하는 사람이다", ReasonTotalizing},
		// 진단명·라벨 — 막음(옮긴 말이어도)
		{"우울증이 있다", ReasonForbiddenDiagnosis},
		{"ADHD 같다", ReasonForbiddenDiagnosis},
		{"'우울증'이라고 말함", ReasonForbiddenDiagnosis},
		{"INTJ 라서 혼자 일한다", ReasonForbiddenLabel},
	}
	for _, tc := range cases {
		t.Run(tc.text, func(t *testing.T) {
			if got := aiTextViolation(tc.text); got != tc.want {
				t.Fatalf("aiTextViolation(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

// 면담·슬랙·연습 결과 추출은 모두 DefaultSystemPrompt 를 쓰므로 주의할 점 규칙이 한 곳에 있다.
func TestSystemPromptAsksForCautions(t *testing.T) {
	for _, want := range []string{`"polarity"`, `"caution"`, `"strength"`, "주의할 점", "관찰된 말·행동"} {
		if !strings.Contains(DefaultSystemPrompt, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
}

// 팀원이 든 해명·외부 요인은 주의할 점으로 쌓지 않는다. 팀장이 본 행동과 강점은 그대로.
func TestExplanationIsNotCaution(t *testing.T) {
	excuse := "일정이 늘어난 건 본인은 중간에 긴급 버그 2건이 끼어들었다고 함"
	seen := "일정이 바뀌어도 먼저 알려 주지 않은 적이 2번 있다"
	base := map[string]any{"relation": "new", "hypothesis_id": nil, "scenario_id": nil, "situation": nil}
	with := func(over map[string]any) map[string]any {
		m := cand(base)
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	cases := []struct {
		name string
		over map[string]any
		keep bool
	}{
		{"해명(말) + 주의할 점 → 버림", map[string]any{"quote": excuse, "polarity": "caution", "behavior": "긴급 버그가 끼어들었다고 말함"}, false},
		{"행동 서술에만 까닭 → 버림", map[string]any{"quote": "본인은 중간에 긴급 버그 2건", "polarity": "caution", "behavior": "일정이 늘어난 이유로 긴급 버그를 듦"}, false},
		{"본 행동(did)은 해명이 아님", map[string]any{"quote": seen, "mode": "did", "grade": "G1", "polarity": "caution", "behavior": "일정이 바뀌어도 먼저 알리지 않음 2회"}, true},
		{"해명이 아닌 말 주의할 점", map[string]any{"polarity": "caution"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, []map[string]any{with(tc.over)}, nil))
			if kept := len(res.Candidates) == 1; kept != tc.keep {
				t.Fatalf("candidates = %+v rejected = %+v", res.Candidates, res.Rejected)
			}
			if !tc.keep && (len(res.Rejected) != 1 || res.Rejected[0].Reason != ReasonExplanationNotCaution) {
				t.Fatalf("rejected = %+v", res.Rejected)
			}
		})
	}
}
