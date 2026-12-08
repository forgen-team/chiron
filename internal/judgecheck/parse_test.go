package judgecheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
)

func testInput() Input {
	sit := "마감 압박"
	return Input{
		Member: "⟦P1⟧",
		Judgments: []Judgment{
			{Ref: "j1", AxisKey: "stress_signs", AxisLabel: "스트레스 드러남", Statement: "⟦P1⟧은 압박이 있으면 말이 줄어든다", Situation: &sit},
			{Ref: "j2", AxisKey: "blocked", AxisLabel: "막혔을 때 행동", Statement: "막히면 혼자 오래 붙잡는다"},
		},
		Evidence: []Evidence{{Ref: "e1", AxisKey: "stress_signs", Mode: "said", Grade: "G2", Quote: "마감 주에는 회의에서 거의 말을 안 했다고 함"}},
		Messages: []Message{
			{Ref: "m1", Text: "마감이라 바쁘지만 진행 상황은 먼저 공유할게요. 오후에 다시 알릴게요"},
			{Ref: "m2", Text: "막히면 반나절은 혼자 보고 그다음에 물어볼게요"},
		},
	}
}

func finding(j, verdict, source, ref, quote string, reason any) map[string]any {
	return map[string]any{"judgment": j, "verdict": verdict, "source": source, "ref": ref, "quote": quote, "reason": reason}
}

func parse(t *testing.T, items ...map[string]any) Result {
	t.Helper()
	in := testInput()
	p, err := BuildPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"findings": items})
	res, err := Parse(string(b), p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// 계약: 지어낸 인용·잘못된 열거값·없는 ref·다른 축 근거·라벨 인용은 버리고 이유를 남긴다.
func TestParseDropsWithReason(t *testing.T) {
	cases := []struct {
		name string
		item map[string]any
		want Reason
	}{
		{"made-up quote", finding("j1", "supports", "slack", "m1", "회의 때 한마디도 안 했다", nil), ReasonQuoteNotInSource},
		{"quote from another message", finding("j1", "supports", "slack", "m1", "반나절은 혼자 보고", nil), ReasonQuoteNotInSource},
		{"bad verdict", finding("j1", "maybe", "slack", "m1", "진행 상황은 먼저 공유할게요", nil), ReasonBadVerdict},
		{"bad source", finding("j1", "supports", "email", "m1", "진행 상황은 먼저 공유할게요", nil), ReasonBadSource},
		{"evidence ref under slack", finding("j1", "supports", "slack", "e1", "거의 말을 안 했다", nil), ReasonUnknownRef},
		{"unknown judgment", finding("j9", "supports", "slack", "m1", "진행 상황은 먼저 공유할게요", nil), ReasonUnknownJudgment},
		{"evidence of another axis", finding("j2", "supports", "evidence", "e1", "거의 말을 안 했다", nil), ReasonAxisMismatch},
		{"too short", finding("j1", "supports", "slack", "m1", "마", nil), ReasonQuoteTooShort},
		{"too long", finding("j1", "supports", "slack", "m1", strings.Repeat("가", 201), nil), ReasonQuoteTooLong},
		{"extra field", map[string]any{"judgment": "j1", "verdict": "supports", "source": "slack", "ref": "m1", "quote": "진행 상황", "reason": nil, "score": 1}, ReasonBadShape},
		{"missing field", map[string]any{"judgment": "j1", "verdict": "supports", "source": "slack", "quote": "진행 상황"}, ReasonBadShape},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := parse(t, c.item)
			if len(res.Findings) != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != c.want {
				t.Fatalf("got findings %+v rejected %+v, want one %s", res.Findings, res.Rejected, c.want)
			}
		})
	}
}

// 라벨·진단이 든 인용은 버린다(인용은 비울 수 없음). 금지어 검사는 internal/extract 목록을 쓴다.
func TestParseDropsLabelQuote(t *testing.T) {
	in := testInput()
	in.Messages = append(in.Messages, Message{Ref: "m3", Text: "저 INFP 라서 회의가 힘들어요"})
	p, err := BuildPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"findings": []any{finding("j1", "supports", "slack", "m3", "저 INFP 라서 회의가 힘들어요", nil)}})
	res, err := Parse(string(b), p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 0 || res.Rejected[0].Reason != ReasonForbiddenInQuote {
		t.Fatalf("label quote kept: %+v", res)
	}
}

// AI 가 쓴 설명(reason)은 감정 판정·라벨·단정이면 비우고, 인용은 남긴다.
func TestParseClearsForbiddenReason(t *testing.T) {
	cases := []struct {
		reason string
		want   Reason
	}{
		{"마감 때 불안해 보인다", "emotion_judgment"},
		{"리뷰 때 화가 난 듯 짧게 답함", "emotion_judgment"},
		{"회의에서 슬퍼 보인다", "emotion_judgment"},
		{"일정을 걱정하는 듯 자주 물음", "emotion_judgment"},
		{"요즘 무기력함", "emotion_judgment"},
		{"오후에는 피곤해 보인다", "emotion_judgment"},
		{"내향형이라 말이 적다", "forbidden_label"},
		{"원래 말이 없는 사람이다", "totalizing_statement"},
		{strings.Repeat("말", MaxReasonRunes+1), ReasonReasonTooLong},
	}
	for _, c := range cases {
		res := parse(t, finding("j1", "supports", "evidence", "e1", "거의 말을 안 했다고 함", c.reason))
		if len(res.Findings) != 1 {
			t.Fatalf("%q: finding dropped %+v", c.reason, res)
		}
		f := res.Findings[0]
		if f.Reason != "" || len(f.Adjusted) != 1 || f.Adjusted[0].Reason != c.want {
			t.Errorf("%q: reason %q adjusted %+v, want cleared (%s)", c.reason, f.Reason, f.Adjusted, c.want)
		}
	}
	// 관찰된 말·행동만 쓴 설명은 남는다('걱정 없이' 같은 쓰임은 추측 꼴이 아니라 통과).
	for _, plain := range []string{"마감 중에도 먼저 알리겠다고 씀", "걱정 없이 진행하겠다고 씀", "불편한 점을 바로 물어봄"} {
		ok := parse(t, finding("j1", "contradicts", "slack", "m1", "진행 상황은 먼저 공유할게요", plain))
		if len(ok.Findings) != 1 || ok.Findings[0].Reason == "" {
			t.Fatalf("%q: a plain reason was cleared: %+v", plain, ok)
		}
	}
}

// 인용은 보낸 가명본의 정확한 조각으로 남고(공백·따옴표 정규화), 같은 인용 두 번·상한 초과는 버린다.
func TestParseKeepsExactSliceAndLimits(t *testing.T) {
	res := parse(t,
		finding("j1", "contradicts", "slack", "m1", "  진행 상황은   먼저 공유할게요…", nil),
		finding("j1", "contradicts", "slack", "m1", "진행 상황은 먼저 공유할게요", nil),
	)
	if len(res.Findings) != 1 || res.Rejected[0].Reason != ReasonDuplicate {
		t.Fatalf("got %+v", res)
	}
	f := res.Findings[0]
	if f.Quote != "진행 상황은 먼저 공유할게요" || testInput().Messages[0].Text[f.QuoteStart:f.QuoteEnd] != f.Quote {
		t.Fatalf("quote %q [%d:%d]", f.Quote, f.QuoteStart, f.QuoteEnd)
	}
	many := []map[string]any{}
	for i := 0; i < MaxFindings+2; i++ {
		j := "j1"
		if i%2 == 1 {
			j = "j2"
		}
		many = append(many, finding(j, "supports", "slack", "m1", []string{"마감이라", "바쁘지만", "진행 상황은", "먼저 공유할게요", "오후에", "다시 알릴게요"}[i%6], nil))
	}
	res = parse(t, many...)
	if len(res.Findings) > MaxFindings {
		t.Fatalf("kept %d findings, cap %d", len(res.Findings), MaxFindings)
	}
}

// 응답 전체가 계약 밖이면(JSON 아님, 모르는 최상위 필드, findings 없음) 오류. 가명본이 아닌 입력도 거부.
func TestParseWholeReplyErrors(t *testing.T) {
	in := testInput()
	p, _ := BuildPrompt(in)
	for reply, want := range map[string]error{
		"판단을 봤어요":                       ErrNotJSON,
		`{"findings":[],"summary":"x"}`: ErrContract,
		`{"results":[]}`:                ErrContract,
	} {
		if _, err := Parse(reply, p.User, in); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", reply, err, want)
		}
	}
	raw := in
	raw.Messages = []Message{{Ref: "m1", Text: "김지은 님이 말한 원문"}}
	if _, err := Parse(`{"findings":[]}`, p.User, raw); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unsent text accepted: %v", err)
	}
	empty, err := Parse("```json\n{\"findings\":[]}\n```", p.User, in)
	if err != nil || len(empty.Findings) != 0 {
		t.Errorf("fenced empty reply: %+v %v", empty, err)
	}
}

// 고정 프롬프트의 낱말(MBTI·DISC·Big Five)이 이름 후보로 걸려 보류되지 않는다(aisend 와 같은 예외).
func TestPromptPassesTheLeakCheck(t *testing.T) {
	p, err := BuildPrompt(testInput())
	if err != nil {
		t.Fatal(err)
	}
	findings, err := pseudo.Check("[system]\n"+p.System+"\n\n[user]\n"+p.User, pseudo.Dict{Exceptions: []string{"Big Five"}})
	if err == nil {
		err = pseudo.Gate(findings)
	}
	if err != nil {
		t.Fatalf("fixed prompt does not pass the leak check: %v %+v", err, findings)
	}
}
