package persona

import (
	"strings"
	"testing"
)

// 내 판단: 확인 안 된 판단이 있는 축은 준비에서 앞당겨지고(가중 [제안값]),
// 이유에 "내 판단 확인"이 붙고, 판단을 확인할 종류(과거 사례·관찰)를 고르며, 멈춤 조건을 막는다.
func TestJudgedAxisIsCheckedFirst(t *testing.T) {
	judged := func(a *AxisState) { a.Judgments = []string{"막히면 혼자 오래 붙잡는다"} }
	cases := []struct {
		name  string
		in    SelectInput
		check func(t *testing.T, sel Selection)
	}{
		{"judged unknown axis comes first with B and a check reason", withAxis(baseInput(), "channel", judged), func(t *testing.T, sel Selection) {
			q := sel.Questions[0]
			if q.AxisKey != "channel" || q.Kind != KindPast || !strings.Contains(q.Reason, "내 판단 확인: 「막히면 혼자 오래 붙잡는다」") {
				t.Fatalf("first question %+v", q)
			}
			if len(sel.Observations) == 0 || sel.Observations[0].AxisKey != "channel" || !strings.Contains(sel.Observations[0].Reason, "내 판단 확인") {
				t.Fatalf("observations %+v, want the judged axis first", sel.Observations)
			}
		}},
		{"sensitive judged axis keeps the gentle kinds", withAxis(baseInput(), "stress_signs", judged), func(t *testing.T, sel Selection) {
			for _, p := range sel.Questions {
				if p.AxisKey == "stress_signs" && p.Kind == KindPast {
					t.Fatalf("sensitive axis asked with a past case first: %+v", p)
				}
			}
			for _, p := range sel.Observations {
				if p.AxisKey == "stress_signs" {
					t.Fatalf("sensitive judged axis got an observation task: %+v", p)
				}
			}
		}},
		{"no judgment, no reason", baseInput(), func(t *testing.T, sel Selection) {
			for _, p := range append(sel.Questions, sel.Observations...) {
				if strings.Contains(p.Reason, "내 판단") {
					t.Fatalf("reason without a judgment: %+v", p)
				}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sel := SelectScenarios(c.in)
			checkInvariants(t, c.in, sel)
			c.check(t, sel)
		})
	}
}

// 모든 축이 중간 이상이어도 확인 안 된 내 판단이 남아 있으면 '확인할 것 1개'로 멈추지 않는다.
func TestUncheckedJudgmentBlocksSettled(t *testing.T) {
	in := baseInput()
	for i := range in.Axes {
		in.Axes[i].Level = Medium
		in.Axes[i].SaidN, in.Axes[i].DidN = 2, 1
	}
	if !Settled(in.Axes) {
		t.Fatal("all medium should settle")
	}
	in = withAxis(in, "feedback", func(a *AxisState) { a.Judgments = []string{"리뷰를 받으면 바로 고친다"} })
	if Settled(in.Axes) {
		t.Fatal("an unchecked judgment still settled the prep")
	}
	sel := SelectScenarios(in)
	if sel.Confirm || len(sel.Questions) == 0 || sel.Questions[0].AxisKey != "feedback" {
		t.Fatalf("selection %+v, want the judged axis first", sel.Questions)
	}
}
