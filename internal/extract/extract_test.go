package extract

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const testNote = "⟦P3⟧ 님과 1:1. 반나절 넘으면 묻기로 정했는데 지난번엔 리뷰어가 선배라 못 물었다고 함.\n" +
	"회의에서 반대 의견이 나오자 ⟦P3⟧ 는 바로 \"근거 문서부터 볼게요\"라고 말하고 문서를 열었다.\n" +
	"요즘 장애 당번이 겹쳐서 잠을 못 잤다고 함. 에너지는 5점 중 2라고 본인이 말함.\n" +
	"내가 보기엔 이번 주 내내 지쳐 있었다.\n" +
	"허리 수술 때문에 다음 달 병원에 간다고 함. 예전에 ADHD 진단을 받았다고 함.\n" +
	"본인이 MBTI 는 INFP 라고 함.\n" +
	"내가 보기엔 불안해 보였다.\n" +
	"이번 주에 밤 11시 넘어 커밋한 날이 네 번이었다.\n" +
	"요즘 번아웃 같다. 목소리에 힘이 없고 무기력하다. 의욕이 떨어진 것 같다.\n" +
	"일정이 늘어난 건 본인은 중간에 긴급 버그 2건이 끼어들었다고 함.\n" +
	"일정이 바뀌어도 먼저 알려 주지 않은 적이 2번 있다."

func testInput() Input {
	return Input{
		Member: "⟦P3⟧",
		Axes: []Axis{
			{Key: "blocked", Label: "막혔을 때 행동", Description: "막혔을 때 묻는 시점과 방식", Kind: AxisTrait},
			{Key: "feedback", Label: "피드백 수용", Description: "반대 의견·리뷰를 받은 뒤 행동", Kind: AxisTrait},
			{Key: "stress_signs", Label: "스트레스 드러남", Description: "버거울 때 보이는 말·행동", Kind: AxisTrait, Sensitive: true},
			{Key: "st_energy", Label: "에너지", Description: "1 지쳐 있음 ~ 5 넘침", Kind: AxisState, Sensitive: true},
			{Key: "st_stress", Label: "스트레스", Description: "1 여유 ~ 5 버거움", Kind: AxisState, Sensitive: true},
		},
		AskedItems: []AskedItem{{ScenarioID: "sc_1", Kind: "B_past", AxisKey: "blocked", Text: "물어보려다 안 물어본 적이 있다면?", Outcome: "asked"}},
		ActiveHypotheses: []Hypothesis{
			{ID: "h_12", AxisKey: "blocked", Statement: "막히면 바로 묻는다"},
			{ID: "h_20", AxisKey: "feedback", Statement: "반대 의견을 들으면 근거를 먼저 찾는다"},
		},
		SituationTags: []string{"마감 압박", "리뷰어가 선배"},
		Note:          testNote,
	}
}

// cand returns a valid evidence candidate as a map so cases can change one field.
func cand(over map[string]any) map[string]any {
	m := map[string]any{
		"axis_key": "blocked", "mode": "said", "grade": "G2",
		"quote":     "반나절 넘으면 묻기로 정했는데 지난번엔 리뷰어가 선배라 못 물었다고 함",
		"situation": "리뷰어가 선배", "behavior": "묻기를 미룬다",
		"relation": "contradict", "hypothesis_id": "h_12", "proposed_statement": nil,
		"user_interpretation": false, "sensitive": []string{}, "scenario_id": "sc_1",
	}
	for k, v := range over {
		if v == drop {
			delete(m, k)
			continue
		}
		m[k] = v
	}
	return m
}

func state(over map[string]any) map[string]any {
	m := map[string]any{
		"axis_key": "st_energy", "quote": "요즘 장애 당번이 겹쳐서 잠을 못 잤다고 함",
		"quote_kind": "self_report", "stated_level": nil,
	}
	for k, v := range over {
		m[k] = v
	}
	return m
}

type dropMarker struct{}

var drop = dropMarker{}

func reply(t *testing.T, cands []map[string]any, states []map[string]any) string {
	t.Helper()
	body := map[string]any{"candidates": cands, "unanswered_axes": []string{}, "state_candidates": states}
	if cands == nil {
		body["candidates"] = []any{}
	}
	if states == nil {
		body["state_candidates"] = []any{}
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal reply: %v", err)
	}
	return string(b)
}

// sent returns the user text BuildPrompt would send for in.
func sent(t *testing.T, in Input) string {
	t.Helper()
	p, err := BuildPrompt(in, Templates{})
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	return p.User
}

func mustParse(t *testing.T, r string) Result {
	t.Helper()
	in := testInput()
	res, err := Parse(r, sent(t, in), in)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return res
}

func hasAdjust(adj []Adjustment, field string, r Reason) bool {
	for _, a := range adj {
		if a.Field == field && a.Reason == r {
			return true
		}
	}
	return false
}

func TestParseNormal(t *testing.T) {
	res := mustParse(t, reply(t, []map[string]any{cand(nil)}, []map[string]any{state(nil)}))
	if len(res.Rejected) != 0 || len(res.Candidates) != 1 || len(res.StateCandidates) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	c := res.Candidates[0]
	if testNote[c.QuoteStart:c.QuoteEnd] != c.Quote || c.Quote != "반나절 넘으면 묻기로 정했는데 지난번엔 리뷰어가 선배라 못 물었다고 함" {
		t.Fatalf("quote span = %q", c.Quote)
	}
	if c.HypothesisID != "h_12" || c.ScenarioID != "sc_1" || c.Situation != "리뷰어가 선배" || c.SituationNew {
		t.Fatalf("fields = %+v", c)
	}
	if c.DefaultDiscard || c.SensitiveAxis || len(c.Adjusted) != 0 || res.Contract != ContractVersion {
		t.Fatalf("flags = %+v", c)
	}
	s := res.StateCandidates[0]
	if s.StatedLevel != nil || testNote[s.QuoteStart:s.QuoteEnd] != s.Quote {
		t.Fatalf("state = %+v", s)
	}
}

func TestParseEmptyIsNotError(t *testing.T) {
	res := mustParse(t, `{"candidates":[]}`)
	if len(res.Candidates) != 0 || res.StateCandidates == nil || res.UnansweredAxes == nil || res.Rejected == nil {
		t.Fatalf("empty result should have non-nil empty slices: %+v", res)
	}
}

// TestCandidateRejections: each case is one bad field; the candidate is dropped with that reason.
func TestCandidateRejections(t *testing.T) {
	cases := []struct {
		name string
		over map[string]any
		want Reason
	}{
		{"지어낸 인용", map[string]any{"quote": "반나절 넘으면 바로 묻는다고 함"}, ReasonQuoteNotInNote},
		{"고쳐 쓴 인용(조사 바뀜)", map[string]any{"quote": "반나절이 넘으면 묻기로 정했는데"}, ReasonQuoteNotInNote},
		{"가운데 말줄임", map[string]any{"quote": "반나절 넘으면 … 못 물었다고 함"}, ReasonQuoteNotInNote},
		{"끝을 한 글자 넘김", map[string]any{"quote": "내가 보기엔 불안해 보였다.."}, ReasonQuoteNotInNote},
		{"빈 인용", map[string]any{"quote": "  "}, ReasonQuoteTooShort},
		{"한 글자 인용", map[string]any{"quote": "함"}, ReasonQuoteTooShort},
		{"모르는 축", map[string]any{"axis_key": "personality"}, ReasonUnknownAxis},
		{"상태 축에 근거 후보", map[string]any{"axis_key": "st_energy"}, ReasonAxisKindMismatch},
		{"잘못된 mode", map[string]any{"mode": "heard"}, ReasonBadMode},
		{"잘못된 grade", map[string]any{"grade": "G6"}, ReasonBadGrade},
		{"G1 인데 said", map[string]any{"grade": "G1"}, ReasonGradeModeMismatch},
		{"G2 인데 did", map[string]any{"mode": "did"}, ReasonGradeModeMismatch},
		{"잘못된 relation", map[string]any{"relation": "maybe"}, ReasonBadRelation},
		{"support 인데 id 없음", map[string]any{"relation": "support", "hypothesis_id": nil}, ReasonMissingHypothesis},
		{"없는 가설 id", map[string]any{"hypothesis_id": "h_99"}, ReasonUnknownHypothesis},
		{"다른 축 가설", map[string]any{"hypothesis_id": "h_20"}, ReasonHypothesisAxisMismatch},
		{"여분 필드", map[string]any{"confidence": 0.9}, ReasonBadShape},
		{"타입 불일치", map[string]any{"user_interpretation": "yes"}, ReasonBadShape},
		{"필수 필드 빠짐", map[string]any{"mode": drop}, ReasonBadMode},
		{"인용에 성격 유형 라벨", map[string]any{"quote": "본인이 MBTI 는 INFP 라고 함"}, ReasonForbiddenInQuote},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, []map[string]any{cand(tc.over)}, nil))
			if len(res.Candidates) != 0 {
				t.Fatalf("candidate kept: %+v", res.Candidates[0])
			}
			if len(res.Rejected) != 1 || res.Rejected[0].Reason != tc.want || res.Rejected[0].Section != SectionCandidates {
				t.Fatalf("rejected = %+v, want %s", res.Rejected, tc.want)
			}
		})
	}
}

// TestQuoteBoundaries: substring checks at the edges of the note and across normalization.
func TestQuoteBoundaries(t *testing.T) {
	cases := []struct {
		name, quote, want string
	}{
		{"원문 맨 앞", "⟦P3⟧ 님과 1:1.", "⟦P3⟧ 님과 1:1."},
		{"원문 맨 끝", "내가 보기엔 불안해 보였다.", "내가 보기엔 불안해 보였다."},
		{"줄바꿈을 공백으로", "못 물었다고 함. 회의에서", "못 물었다고 함.\n회의에서"},
		{"공백 여러 개", "못   물었다고  함", "못 물었다고 함"},
		{"굽은 따옴표", "바로 “근거 문서부터 볼게요”라고", "바로 \"근거 문서부터 볼게요\"라고"},
		{"낫표", "바로 「근거 문서부터 볼게요」라고", "바로 \"근거 문서부터 볼게요\"라고"},
		{"앞뒤 공백", "  지난번엔 리뷰어가  ", "지난번엔 리뷰어가"},
		{"끝 말줄임", "반나절 넘으면 묻기로 정했는데 지난번엔 …", "반나절 넘으면 묻기로 정했는데 지난번엔"},
		{"앞 말줄임(...)", "...묻기로 정했는데", "묻기로 정했는데"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{"quote": tc.quote})}, nil))
			if len(res.Candidates) != 1 {
				t.Fatalf("rejected: %+v", res.Rejected)
			}
			c := res.Candidates[0]
			if c.Quote != tc.want || testNote[c.QuoteStart:c.QuoteEnd] != tc.want {
				t.Fatalf("quote = %q, want exact note slice %q", c.Quote, tc.want)
			}
		})
	}
}

func TestQuoteLength(t *testing.T) {
	in := testInput()
	in.Note = strings.Repeat("가", MaxQuoteRunes+5)
	for _, tc := range []struct {
		n    int
		want Reason
	}{{MaxQuoteRunes, ""}, {MaxQuoteRunes + 1, ReasonQuoteTooLong}, {MinQuoteRunes, ""}} {
		r := reply(t, []map[string]any{cand(map[string]any{"quote": strings.Repeat("가", tc.n)})}, nil)
		res, err := Parse(r, sent(t, in), in)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		got := Reason("")
		if len(res.Rejected) > 0 {
			got = res.Rejected[0].Reason
		}
		if got != tc.want {
			t.Fatalf("n=%d reason = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestFieldClearing: guardrail violations in model-written fields clear that field only.
func TestFieldClearing(t *testing.T) {
	cases := []struct {
		name  string
		over  map[string]any
		field string
		want  Reason
	}{
		{"behavior 에 MBTI", map[string]any{"behavior": "INTJ 답게 혼자 해결한다"}, "behavior", ReasonForbiddenLabel},
		{"behavior 에 성격 검사", map[string]any{"behavior": "DISC 유형상 신중하다"}, "behavior", ReasonForbiddenLabel},
		{"behavior 에 진단명", map[string]any{"behavior": "ADHD 때문에 미룬다"}, "behavior", ReasonForbiddenDiagnosis},
		{"situation 에 감정 판정", map[string]any{"situation": "불안해할 때"}, "situation", ReasonEmotionJudgment},
		{"behavior 에 감정 판정", map[string]any{"behavior": "위축되어 묻지 못한다"}, "behavior", ReasonEmotionJudgment},
		{"새 가설이 사람 단정", map[string]any{"relation": "new", "hypothesis_id": nil, "proposed_statement": "조심스러운 사람이다"}, "proposed_statement", ReasonTotalizing},
		{"새 가설에 성격", map[string]any{"relation": "new", "hypothesis_id": nil, "proposed_statement": "소심한 성격이라 묻지 않는다"}, "proposed_statement", ReasonTotalizing},
		{"없는 질문 id", map[string]any{"scenario_id": "sc_404"}, "scenario_id", ReasonUnknownScenario},
		{"new 인데 hypothesis_id", map[string]any{"relation": "new", "proposed_statement": "상대가 선배면 묻기를 미룬다"}, "hypothesis_id", ReasonRelationFieldMismatch},
		{"contradict 인데 새 문장", map[string]any{"proposed_statement": "상대가 선배면 묻기를 미룬다"}, "proposed_statement", ReasonRelationFieldMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, []map[string]any{cand(tc.over)}, nil))
			if len(res.Candidates) != 1 {
				t.Fatalf("candidate dropped: %+v", res.Rejected)
			}
			c := res.Candidates[0]
			if !hasAdjust(c.Adjusted, tc.field, tc.want) {
				t.Fatalf("adjusted = %+v, want %s/%s", c.Adjusted, tc.field, tc.want)
			}
			got := map[string]string{"behavior": c.Behavior, "situation": c.Situation,
				"proposed_statement": c.ProposedStatement, "scenario_id": c.ScenarioID, "hypothesis_id": c.HypothesisID}
			if got[tc.field] != "" {
				t.Fatalf("%s not cleared: %q", tc.field, got[tc.field])
			}
		})
	}
}

func TestNewHypothesisKept(t *testing.T) {
	res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{
		"relation": "new", "hypothesis_id": nil, "proposed_statement": "리뷰어가 선배일 때 묻기를 미룬다",
		"situation": "회의 중 반대 의견",
	})}, nil))
	c := res.Candidates[0]
	if c.ProposedStatement != "리뷰어가 선배일 때 묻기를 미룬다" || c.HypothesisID != "" || !c.SituationNew {
		t.Fatalf("candidate = %+v", c)
	}
}

func TestSensitive(t *testing.T) {
	t.Run("민감 내용은 기본 버림, 가설 문장 없음", func(t *testing.T) {
		res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{
			"quote": "허리 수술 때문에 다음 달 병원에 간다고 함", "relation": "new", "hypothesis_id": nil,
			"proposed_statement": "수술 일정이 있으면 일을 미룬다", "sensitive": []string{"health", "HEALTH"},
		})}, nil))
		c := res.Candidates[0]
		if !c.DefaultDiscard || c.ProposedStatement != "" || len(c.SensitiveFlags) != 1 || c.SensitiveFlags[0] != SensHealth {
			t.Fatalf("candidate = %+v", c)
		}
		if !hasAdjust(c.Adjusted, "proposed_statement", ReasonSensitiveNoHypothesis) {
			t.Fatalf("adjusted = %+v", c.Adjusted)
		}
	})
	t.Run("모르는 민감 표시는 other", func(t *testing.T) {
		res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{"sensitive": []string{"mental"}})}, nil))
		c := res.Candidates[0]
		if !c.DefaultDiscard || c.SensitiveFlags[0] != SensOther || !hasAdjust(c.Adjusted, "sensitive", ReasonUnknownSensitiveFlag) {
			t.Fatalf("candidate = %+v", c)
		}
	})
	t.Run("인용에 진단명이면 health 로 돌림", func(t *testing.T) {
		res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{"quote": "예전에 ADHD 진단을 받았다고 함"})}, nil))
		c := res.Candidates[0]
		if !c.DefaultDiscard || c.SensitiveFlags[0] != SensHealth || !hasAdjust(c.Adjusted, "sensitive", ReasonDiagnosisInQuote) {
			t.Fatalf("candidate = %+v", c)
		}
	})
	t.Run("민감 축은 표시만, 기본 버림 아님", func(t *testing.T) {
		res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{
			"axis_key": "stress_signs", "relation": "new", "hypothesis_id": nil, "proposed_statement": nil,
		})}, nil))
		c := res.Candidates[0]
		if !c.SensitiveAxis || c.DefaultDiscard {
			t.Fatalf("candidate = %+v", c)
		}
	})
}

func TestUserInterpretationQuoteKept(t *testing.T) {
	// 사용자가 쓴 감정 표현은 인용으로는 남고 user_interpretation 으로 표시된다(지시 4).
	res := mustParse(t, reply(t, []map[string]any{cand(map[string]any{
		"axis_key": "stress_signs", "relation": "new", "hypothesis_id": nil,
		"quote": "내가 보기엔 불안해 보였다", "user_interpretation": true, "behavior": nil,
	})}, nil))
	if len(res.Candidates) != 1 || !res.Candidates[0].UserInterpretation {
		t.Fatalf("result = %+v", res)
	}
}

func TestStateCandidates(t *testing.T) {
	two := 2
	lvl := "에너지는 5점 중 2라고 본인이 말함"
	cases := []struct {
		name      string
		over      map[string]any
		reject    Reason
		level     *int
		adjReason Reason
	}{
		{"정상(단계 비움)", nil, "", nil, ""},
		{"사용자 관찰", map[string]any{"quote": "이번 주에 밤 11시 넘어 커밋한 날이 네 번이었다", "quote_kind": "user_assessment"}, "", nil, ""},
		// 정책 3: 팀장이 쓴 감정 평가는 상태 후보로 올리지 않는다(본인 말은 남김).
		{"팀장 감정 평가(지쳐)", map[string]any{"quote": "내가 보기엔 이번 주 내내 지쳐 있었다", "quote_kind": "user_assessment"}, ReasonEmotionAssessment, nil, ""},
		{"팀장 감정 평가(번아웃)", map[string]any{"quote": "요즘 번아웃 같다", "quote_kind": "user_assessment"}, ReasonEmotionAssessment, nil, ""},
		{"팀장 감정 평가(무기력)", map[string]any{"quote": "목소리에 힘이 없고 무기력하다", "quote_kind": "user_assessment"}, ReasonEmotionAssessment, nil, ""},
		{"팀장 감정 평가(의욕)", map[string]any{"axis_key": "st_stress", "quote": "의욕이 떨어진 것 같다", "quote_kind": "user_assessment"}, ReasonEmotionAssessment, nil, ""},
		{"팀장 감정 평가(불안)", map[string]any{"quote": "내가 보기엔 불안해 보였다", "quote_kind": "user_assessment"}, ReasonEmotionAssessment, nil, ""},
		{"단계 채움 거부", map[string]any{"level": 2}, ReasonLevelFilled, nil, ""},
		{"단계 채움(문자열)", map[string]any{"level": "낮음"}, ReasonLevelFilled, nil, ""},
		{"level null 은 허용", map[string]any{"level": nil}, "", nil, ""},
		{"본인이 말한 숫자", map[string]any{"quote": lvl, "stated_level": 2}, "", &two, ""},
		{"원문에 없는 숫자", map[string]any{"quote": lvl, "stated_level": 3}, "", nil, ReasonLevelNotInQuote},
		{"숫자 없는 인용에 단계", map[string]any{"stated_level": 2}, "", nil, ReasonLevelNotInQuote},
		{"사용자 평가에 단계", map[string]any{"quote": lvl, "quote_kind": "user_assessment", "stated_level": 2}, "", nil, ReasonLevelNotSelfReport},
		{"범위 밖 단계", map[string]any{"quote": lvl, "stated_level": 7}, "", nil, ReasonLevelOutOfRange},
		{"소수 단계", map[string]any{"quote": lvl, "stated_level": 2.5}, ReasonBadShape, nil, ""},
		{"성향 축에 상태 후보", map[string]any{"axis_key": "blocked"}, ReasonAxisKindMismatch, nil, ""},
		{"모르는 축", map[string]any{"axis_key": "st_mood"}, ReasonUnknownAxis, nil, ""},
		{"잘못된 quote_kind", map[string]any{"quote_kind": "inferred"}, ReasonBadQuoteKind, nil, ""},
		{"지어낸 인용", map[string]any{"quote": "요즘 너무 지쳤다고 함"}, ReasonQuoteNotInNote, nil, ""},
		{"여분 필드", map[string]any{"mood": "tired"}, ReasonBadShape, nil, ""},
		{"진단명 인용", map[string]any{"quote": "예전에 ADHD 진단을 받았다고 함"}, ReasonForbiddenInQuote, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustParse(t, reply(t, nil, []map[string]any{state(tc.over)}))
			if tc.reject != "" {
				if len(res.StateCandidates) != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != tc.reject {
					t.Fatalf("result = %+v, want reject %s", res, tc.reject)
				}
				return
			}
			if len(res.StateCandidates) != 1 {
				t.Fatalf("dropped: %+v", res.Rejected)
			}
			s := res.StateCandidates[0]
			if (s.StatedLevel == nil) != (tc.level == nil) || (s.StatedLevel != nil && *s.StatedLevel != *tc.level) {
				t.Fatalf("stated_level = %v, want %v", s.StatedLevel, tc.level)
			}
			if tc.adjReason != "" && !hasAdjust(s.Adjusted, "stated_level", tc.adjReason) {
				t.Fatalf("adjusted = %+v, want %s", s.Adjusted, tc.adjReason)
			}
		})
	}
}

func TestQuoteStatesLevel(t *testing.T) {
	cases := []struct {
		quote string
		level int
		want  bool
	}{
		{"5점 중 2라고 함", 2, true},
		{"2/5 정도라고 함", 2, true},
		{"12시까지 일했다고 함", 2, false},
		{"2.5 정도라고 함", 2, false},
		{"두 점쯤이라고 함", 2, true},
		{"세단계 중 가운데", 3, true},
		{"⟦P3⟧ 이 그렇게 말함", 3, false},
		{"이점이 있다고 함", 2, false},
	}
	for _, tc := range cases {
		if got := quoteStatesLevel(tc.quote, tc.level); got != tc.want {
			t.Errorf("quoteStatesLevel(%q, %d) = %v, want %v", tc.quote, tc.level, got, tc.want)
		}
	}
}

func TestLimitsAndDuplicates(t *testing.T) {
	quotes := []string{"⟦P3⟧ 님과", "반나절 넘으면", "묻기로 정했는데", "지난번엔 리뷰어가", "선배라 못", "물었다고 함",
		"회의에서 반대", "의견이 나오자", "문서를 열었다", "요즘 장애", "당번이 겹쳐서", "잠을 못", "본인이 말함"}
	var cands []map[string]any
	for _, q := range quotes {
		cands = append(cands, cand(map[string]any{"quote": q}))
	}
	cands = append([]map[string]any{cand(map[string]any{"quote": quotes[0]})}, cands...)
	res := mustParse(t, reply(t, cands, nil))
	if len(res.Candidates) != MaxCandidates {
		t.Fatalf("kept %d, want %d", len(res.Candidates), MaxCandidates)
	}
	reasons := map[Reason]int{}
	for _, r := range res.Rejected {
		reasons[r.Reason]++
	}
	if reasons[ReasonDuplicate] != 1 || reasons[ReasonTooMany] != 1 {
		t.Fatalf("rejected = %+v", res.Rejected)
	}
}

func TestUnansweredAxes(t *testing.T) {
	res := mustParse(t, `{"candidates":[],"unanswered_axes":["feedback","feedback","nope"]}`)
	if len(res.UnansweredAxes) != 1 || res.UnansweredAxes[0] != "feedback" {
		t.Fatalf("unanswered = %v", res.UnansweredAxes)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Section != SectionUnansweredAxes || res.Rejected[0].Reason != ReasonUnknownAxis {
		t.Fatalf("rejected = %+v", res.Rejected)
	}
}

// TestReplyShape: whole-reply failures versus tolerated wrappers.
func TestReplyShape(t *testing.T) {
	valid := reply(t, []map[string]any{cand(nil)}, nil)
	cases := []struct {
		name  string
		reply string
		err   error // nil = parses with one candidate
	}{
		{"코드펜스", "```json\n" + valid + "\n```", nil},
		{"앞뒤 설명", "결과입니다:\n" + valid + "\n이상입니다.", nil},
		{"JSON 아님", "죄송하지만 이 기록에서는 뽑을 수 없습니다.", ErrNotJSON},
		{"빈 응답", "   ", ErrNotJSON},
		{"잘린 JSON", `{"candidates":[{"axis_key":"blocked"`, ErrNotJSON},
		// llmjson 이 바깥 [] 조각을 꺼내므로 계약 불일치로 걸린다(어느 쪽이든 전체 거부).
		{"주석 포함(설계 예시 모양)", "{\"candidates\":[] // 없음\n}", ErrContract},
		{"최상위 여분 필드", `{"candidates":[],"notes":"x"}`, ErrContract},
		{"최상위 contract 필드", `{"contract":"chiron.extract.v1","candidates":[]}`, ErrContract},
		{"배열 응답", `[{"axis_key":"blocked"}]`, ErrContract},
		{"candidates 없음", `{"unanswered_axes":[]}`, ErrContract},
		{"candidates 가 객체", `{"candidates":{}}`, ErrContract},
		{"null", `null`, ErrContract},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Parse(tc.reply, sent(t, testInput()), testInput())
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil || len(res.Candidates) != 1 {
				t.Fatalf("err = %v, result = %+v", err, res)
			}
		})
	}
}

func TestParseInvalidInput(t *testing.T) {
	in := testInput()
	in.Note = " "
	if _, err := Parse(`{"candidates":[]}`, "", in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v", err)
	}
}

// TestPseudonymTokenQuote: quotes are checked against the pseudonymized note
// that was sent, tokens included (pseudo.Restore may write a longer display
// name than the original surface, so restored text is not the basis).
func TestPseudonymTokenQuote(t *testing.T) {
	in := testInput()
	sentText := sent(t, in)
	tokenQuote := "⟦P3⟧ 는 바로 \"근거 문서부터 볼게요\"라고 말하고"
	r := reply(t, []map[string]any{
		cand(map[string]any{"axis_key": "feedback", "grade": "G1", "mode": "did", "hypothesis_id": "h_20",
			"relation": "support", "quote": tokenQuote, "situation": nil, "scenario_id": nil}),
		cand(map[string]any{"quote": "⟦P9⟧ 님과 1:1."}), // 모델이 지어낸 토큰
		cand(map[string]any{"quote": "김지은 님과 1:1."}),  // 되돌린(실명) 인용
	}, nil)
	res, err := Parse(r, sentText, in)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].Quote != tokenQuote || in.Note[res.Candidates[0].QuoteStart:res.Candidates[0].QuoteEnd] != tokenQuote {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	if len(res.Rejected) != 2 || res.Rejected[0].Reason != ReasonQuoteNotInNote || res.Rejected[1].Reason != ReasonQuoteNotInNote {
		t.Fatalf("rejected = %+v", res.Rejected)
	}

	// 원문(실명)을 note 로 넘기면 보낸 글과 달라 거부된다.
	orig := in
	orig.Note = strings.ReplaceAll(in.Note, "⟦P3⟧", "지은")
	if _, err := Parse(r, sentText, orig); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("original note err = %v", err)
	}
	// 덮어쓴 user 템플릿으로 보낸 글도 기준이 된다.
	p, err := BuildPrompt(in, Templates{User: "입력\n" + InputPlaceholder})
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	if _, err := Parse(r, p.User, in); err != nil {
		t.Fatalf("custom template: %v", err)
	}
}

func TestResultJSONRoundTrip(t *testing.T) {
	// evidence_candidates.payload 에 넣을 검증된 JSON 이 다시 읽힌다.
	res := mustParse(t, reply(t, []map[string]any{cand(nil)}, []map[string]any{state(nil)}))
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Result
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.Candidates[0].Quote != res.Candidates[0].Quote || back.StateCandidates[0].AxisKey != "st_energy" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestNormalizeInvalidUTF8(t *testing.T) {
	note := "앞\xff 뒤  끝"
	n := normalize(note)
	start, end, ok := n.locate("뒤 끝")
	if !ok || note[start:end] != "뒤  끝" {
		t.Fatalf("locate = %d,%d,%v", start, end, ok)
	}
}
