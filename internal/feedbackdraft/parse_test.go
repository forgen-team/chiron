package feedbackdraft

import (
	"encoding/json"
	"errors"
	"testing"
)

func testInput() Input {
	return Input{Member: "⟦P1⟧", Kind: KindStrength, Evidence: []Evidence{
		{Ref: "e1", AxisLabel: "일 받는 방식", Mode: "did", Grade: "G1", ObservedOn: "2026-11-12", Situation: "범위가 열린 일을 받았을 때",
			Behavior: "질문 목록을 먼저 만들어 옴", Quote: "질문 7개를 정리해 와서 범위를 먼저 맞췄다"},
		{Ref: "e2", AxisLabel: "막혔을 때 행동", Mode: "said", Grade: "G2", ObservedOn: "2026-11-05", Quote: "반나절 넘으면 바로 묻겠다고 함"},
	}}
}

func item(refs []string, situation, behavior string, impact any, quote string) map[string]any {
	return map[string]any{"evidence": refs, "situation": situation, "behavior": behavior, "impact": impact, "quote": quote}
}

func parse(t *testing.T, items ...map[string]any) Result {
	t.Helper()
	in := testInput()
	p, err := BuildPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"items": items})
	res, err := Parse(string(b), p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// 근거 id 가 없거나 틀린 항목·지어낸 인용·금지어(감정·성격 단정·진단명·라벨)는 버리고 이유를 남긴다.
func TestParseDropsItemsWithoutValidEvidence(t *testing.T) {
	res := parse(t,
		item([]string{"e1"}, "범위가 열린 일을 받았을 때", "질문 7개를 정리해 와 범위를 먼저 맞췄다", "첫 주 재작업이 없었다", "질문 7개를 정리해 와서"),
		item([]string{}, "회의에서", "질문을 먼저 했다", nil, "질문 7개"),                                      // 근거 없음
		item([]string{"e9"}, "회의에서", "질문을 먼저 했다", nil, "질문 7개"),                                  // 보낸 적 없는 근거
		item([]string{"e2"}, "막혔을 때", "반나절 넘으면 묻겠다고 했다", nil, "기록에 없는 지어낸 인용"),                   // 지어낸 인용
		item([]string{"e1"}, "범위가 열린 일을 받았을 때", "꼼꼼하게 준비한다", nil, "질문 7개를 정리해 와서"),               // 성격 단정(강점도)
		item([]string{"e2"}, "막혔을 때", "불안해서 바로 묻는다", nil, "반나절 넘으면 바로 묻겠다고 함"),                   // 감정 판정
		item([]string{"e2"}, "막혔을 때", "ADHD 때문에 집중이 짧다", nil, "반나절 넘으면 바로 묻겠다고 함"),               // 진단명
		item([]string{"e1"}, "범위가 열린 일을 받았을 때", "질문 7개를 정리해 와 범위를 먼저 맞췄다", nil, "질문 7개를 정리해 와서"), // 중복
	)
	if len(res.Items) != 1 {
		t.Fatalf("items %+v rejected %+v", res.Items, res.Rejected)
	}
	got := res.Items[0]
	if got.QuoteRef != "e1" || got.Quote != "질문 7개를 정리해 와서" || got.Impact != "첫 주 재작업이 없었다" || len(got.Refs) != 1 {
		t.Errorf("kept item %+v", got)
	}
	want := []Reason{ReasonNoEvidence, ReasonUnknownRef, ReasonQuoteNotInSource, ReasonForbidden, ReasonForbidden, ReasonForbidden, ReasonDuplicate}
	if len(res.Rejected) != len(want) {
		t.Fatalf("rejected %+v", res.Rejected)
	}
	for i, r := range want {
		if res.Rejected[i].Reason != r {
			t.Errorf("rejection %d = %s, want %s", i, res.Rejected[i].Reason, r)
		}
	}
}

// 영향에 금지어가 있으면 영향만 비우고(팀장이 채움) 항목은 남긴다. 인용은 인용한 근거 어느 것에서든.
func TestParseClearsJudgingImpact(t *testing.T) {
	res := parse(t, item([]string{"e1", "e2"}, "막혔을 때", "반나절 넘으면 묻기로 했다", "팀이 안심하고 맡길 만큼 성실하다", "바로 묻겠다고"))
	if len(res.Items) != 1 {
		t.Fatalf("rejected %+v", res.Rejected)
	}
	it := res.Items[0]
	if it.Impact != "" || len(it.Adjusted) != 1 || it.Adjusted[0].Field != "impact" || it.QuoteRef != "e2" {
		t.Errorf("item %+v", it)
	}
}

func TestParseRejectsBrokenReplies(t *testing.T) {
	in := testInput()
	p, _ := BuildPrompt(in)
	for reply, want := range map[string]error{
		"그냥 글":                   ErrNotJSON,
		`{"items":[],"extra":1}`: ErrContract,
		`{"candidates":[]}`:      ErrContract,
		`{"items":[{"evidence":["e1"],"situation":"a","behavior":"b","quote":"질문 7개","grade":"G1"}]}`: nil, // 항목 모양 오류는 그 항목만 버림
	} {
		res, err := Parse(reply, p.User, in)
		if !errors.Is(err, want) || (want == nil && (len(res.Items) != 0 || res.Rejected[0].Reason != ReasonBadShape)) {
			t.Errorf("%s: %v %+v", reply, err, res)
		}
	}
	if _, err := Parse(`{"items":[]}`, "다른 글", in); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("quotes not in the sent text: %v", err)
	}
	if _, err := BuildPrompt(Input{Member: "⟦P1⟧", Kind: "praise", Evidence: in.Evidence}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("bad kind built: %v", err)
	}
}

func TestParseKeepsAtMostMaxItems(t *testing.T) {
	items := []map[string]any{}
	for _, b := range []string{"질문을 먼저 했다", "범위를 먼저 맞췄다", "목록을 공유했다", "일정을 물었다", "리뷰를 요청했다", "문서를 남겼다"} {
		items = append(items, item([]string{"e1"}, "회의에서", b, nil, "질문 7개"))
	}
	res := parse(t, items...)
	if len(res.Items) != MaxItems || res.Rejected[0].Reason != ReasonTooMany {
		t.Fatalf("%d items, rejected %+v", len(res.Items), res.Rejected)
	}
}
