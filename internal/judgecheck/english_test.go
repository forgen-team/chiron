package judgecheck

import (
	"strings"
	"testing"
)

// 영어로 쓴 금지 출력: 감정 판정·성격 단정 이유는 비우고(인용은 남김), 라벨·진단명 인용은 버린다.
func TestParseEnglishJudgments(t *testing.T) {
	in := Input{
		Member:    "⟦P1⟧",
		Judgments: []Judgment{{Ref: "j1", AxisKey: "stress_signs", AxisLabel: "Stress", Statement: "Goes quiet under deadline pressure"}},
		Evidence:  []Evidence{{Ref: "e1", AxisKey: "stress_signs", Mode: "said", Grade: "G2", Quote: "Said she barely spoke in meetings in deadline week"}},
		Messages: []Message{{Ref: "m1", Text: "Busy with the deadline but I will share progress first"},
			{Ref: "m2", Text: "As an introvert I prefer to write things down"}},
	}
	p, err := BuildPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	reply := `{"findings":[
		{"judgment":"j1","verdict":"supports","source":"evidence","ref":"e1","quote":"barely spoke in meetings","reason":"She seems anxious when deadlines come"},
		{"judgment":"j1","verdict":"contradicts","source":"slack","ref":"m1","quote":"I will share progress first","reason":"Wrote that she will share progress first"},
		{"judgment":"j1","verdict":"supports","source":"slack","ref":"m1","quote":"Busy with the deadline","reason":"Lazy about updates when busy"},
		{"judgment":"j1","verdict":"supports","source":"slack","ref":"m2","quote":"As an introvert I prefer","reason":null}]}`
	res, err := Parse(reply, p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 3 || len(res.Rejected) != 1 || res.Rejected[0].Reason != ReasonForbiddenInQuote {
		t.Fatalf("findings %+v rejected %+v", res.Findings, res.Rejected)
	}
	reasons := []string{}
	for _, f := range res.Findings {
		reasons = append(reasons, f.Reason)
	}
	if strings.Join(reasons, "|") != "|Wrote that they will share progress first|" {
		t.Errorf("reasons %q", reasons)
	}
	if res.Findings[0].Adjusted[0].Reason != "emotion_judgment" || res.Findings[2].Adjusted[0].Reason != "trait_judgment" {
		t.Errorf("adjustments %+v / %+v", res.Findings[0].Adjusted, res.Findings[2].Adjusted)
	}
}
