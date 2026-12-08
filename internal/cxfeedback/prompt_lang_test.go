package cxfeedback

import (
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
)

// ko 에서는 AI 출력 언어를 넣기 전과 같은 프롬프트가 간다.
func TestKoreanPromptUnchanged(t *testing.T) {
	t.Setenv("CHIRON_LANG", "ko")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(input())
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "prompt_ko.golden", "[system]\n"+p.System+"\n\n[user]\n"+p.User)
}

// en: 까닭 길이 상한만 바꾸고(서버도 영어는 두 배로 센다) 출력 언어 줄을 붙인다.
func TestEnglishPrompt(t *testing.T) {
	t.Setenv("CHIRON_LANG", "en")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(input())
	if err != nil {
		t.Fatal(err)
	}
	if p.System != SystemPrompt("en") || strings.Contains(p.System, "최대 "+strconv.Itoa(MaxReasonRunes)+"자") ||
		!strings.Contains(p.System, "최대 "+strconv.Itoa(2*MaxReasonRunes)+"자") || !strings.Contains(p.System, "출력 언어") {
		t.Fatalf("English prompt:\n%s", p.System)
	}
	if f, err := pseudo.Check(p.System, pseudo.Dict{}); err != nil || len(f) != 0 {
		t.Errorf("English prompt would be held: %+v %v", f, err)
	}
	reply := `{"links":[{"feedback":"q1","feature":"f1","kind":"praise","confidence":0.9,"reason":"` + strings.Repeat("Says booking is faster. ", 9) + `"}]}`
	res, err := Parse(reply, input())
	if err != nil || len(res.Links) != 1 || res.Links[0].Reason == nil {
		t.Fatalf("an English reason within the doubled limit was cleared: %+v %v", res, err)
	}
}
