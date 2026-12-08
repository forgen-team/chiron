package rehearse

import (
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
)

// 영어로 쓴 금지 출력(가짜 AI 응답): 감정·성격 단정·라벨 갈래 요약은 버리고, 라벨·진단명 연습 대답은 거절하고,
// 감정 단정 코치 코멘트는 뺀다. 행동 서술과 영어 이름 토큰 되돌리기는 그대로다.
func TestEnglishPersonaOutputChecked(t *testing.T) {
	table := pseudo.Table{"⟦P1⟧": "Sarah Kim"}
	bs, err := ParseBranches(`{"branches":[
		{"rank":1,"summary":"⟦P1⟧ asks why the scope changed","sample_reply":"Why now?","basis":[{"axis_key":"blocked","hypothesis_id":"h1"}]},
		{"rank":2,"summary":"Gets defensive and anxious","sample_reply":"Fine.","basis":[]},
		{"rank":3,"summary":"Pushes back like a typical introvert","sample_reply":"Can we write it down?","basis":[]},
		{"rank":4,"summary":"Agrees and asks for a written plan","sample_reply":"Send me the doc","basis":[]},
		{"rank":5,"summary":"Suggests moving the payment screen to next week","sample_reply":"What if we cut payments?","basis":[]},
		{"rank":6,"summary":"Diligent as always, takes the extra work","sample_reply":"Sure","basis":[]}]}`, testInjection(), table)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, b := range bs {
		got = append(got, b.Summary)
	}
	if strings.Join(got, "|") != "Sarah Kim asks why the scope changed|Agrees and asks for a written plan|Suggests moving the payment screen to next week" {
		t.Fatalf("branches %q", got)
	}
	if _, err := ParsePractice(`{"reply":"I have ADHD, that's why"}`, nil); err == nil {
		t.Error("a diagnosis in an English practice line was kept")
	}
	if _, err := ParsePractice(`{"reply":"As an INTJ I'd rather plan alone"}`, nil); err == nil {
		t.Error("a label in an English practice line was kept")
	}
	if line, err := ParsePractice(`{"reply":"Honestly I'm frustrated, ⟦P1⟧ needs more time"}`, table); err != nil || line != "Honestly I'm frustrated, Sarah Kim needs more time" {
		t.Errorf("the character's own words were dropped: %q %v", line, err)
	}
	comments, err := ParseCoach(`{"comments":["She seems anxious, so reassure her","Give the reason in your first line","She is lazy, push harder"]}`, nil)
	if err != nil || len(comments) != 1 || comments[0] != "Give the reason in your first line" {
		t.Fatalf("coach %q %v", comments, err)
	}
}
