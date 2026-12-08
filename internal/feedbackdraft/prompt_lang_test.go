package feedbackdraft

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
	p, err := BuildPrompt(testInput())
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "prompt_ko.golden", "[system]\n"+p.System+"\n\n[user]\n"+p.User)
}

// en: 예시 낱말·문장 길이 상한만 바꾸고 출력 언어 줄을 붙인다. 서버 상한도 같은 뜻(영어 두 배)으로 센다.
func TestEnglishPrompt(t *testing.T) {
	t.Setenv("CHIRON_LANG", "en")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(testInput())
	if err != nil {
		t.Fatal(err)
	}
	if p.System != SystemPrompt("en") {
		t.Fatal("English system prompt not used")
	}
	for i := 0; i < len(enExamples); i += 2 {
		if !strings.Contains(DefaultSystemPrompt, enExamples[i]) || strings.Contains(p.System, enExamples[i]) || !strings.Contains(p.System, enExamples[i+1]) {
			t.Errorf("example %q not swapped", enExamples[i])
		}
	}
	if !strings.Contains(p.System, "최대 "+strconv.Itoa(2*MaxSentenceRunes)+"자") || !strings.Contains(p.System, "출력 언어") {
		t.Errorf("English prompt:\n%s", p.System)
	}
	if f, err := pseudo.Check(p.System, pseudo.Dict{Exceptions: []string{"Big Five"}}); err != nil || len(f) != 0 {
		t.Errorf("English prompt would be held: %+v %v", f, err)
	}
	long := strings.Repeat("Shared the plan early. ", 12) // 276 runes, no Hangul
	if s, r := checkSentence(long); r != "" || s == "" {
		t.Errorf("an English sentence within the doubled limit was dropped: %s", r)
	}
	if _, r := checkSentence(strings.Repeat("가", MaxSentenceRunes+1)); r != ReasonSentenceTooLong {
		t.Error("Korean limit changed")
	}
}
