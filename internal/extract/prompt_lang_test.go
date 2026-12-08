package extract

import (
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
)

// ko(Witems 이미지 CHIRON_LANG=ko, 한국어 맥)에서는 AI 출력 언어를 넣기 전과 글자 하나 다르지 않은 프롬프트가 간다.
func TestKoreanPromptUnchanged(t *testing.T) {
	t.Setenv("CHIRON_LANG", "ko")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(testInput(), Templates{})
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "prompt_ko.golden", "[system]\n"+p.System+"\n\n[user]\n"+p.User)
}

// promptCheck is what every package's English prompt test asks: each Korean
// example it swaps is really in the Korean prompt (or the swap would silently
// do nothing), none is left, the output rule is there, and the prompt passes
// the leak check as aisend runs it (no name candidates; "Big Five" is the one
// prompt word aisend lets through).
func promptCheck(t *testing.T, ko, en string, pairs []string) {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(ko, pairs[i]) {
			t.Errorf("example %q is not in the Korean prompt", pairs[i])
		}
		if strings.Contains(en, pairs[i]) || !strings.Contains(en, pairs[i+1]) {
			t.Errorf("example %q not swapped for %q", pairs[i], pairs[i+1])
		}
	}
	if !strings.Contains(en, "출력 언어") || !strings.Contains(en, "영어(English)") {
		t.Error("English prompt lacks the output-language rule")
	}
	f, err := pseudo.Check(en, pseudo.Dict{Exceptions: []string{"Big Five"}})
	if err != nil || len(f) != 0 {
		t.Errorf("English prompt would be held or blocked: %+v %v", f, err)
	}
}

// 출력 언어는 i18n.AILang(기본 i18n.Lang): en 이면 같은 지시 + 영어 예시 + 출력 언어 줄. 영어 예시는 금지어 검사를 지난다.
func TestEnglishPrompt(t *testing.T) {
	t.Setenv("CHIRON_LANG", "en")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(testInput(), Templates{})
	if err != nil {
		t.Fatal(err)
	}
	if p.System != SystemPrompt("en") || p.System == DefaultSystemPrompt {
		t.Fatal("English system prompt not used")
	}
	promptCheck(t, DefaultSystemPrompt, p.System, enExamples)
	for _, want := range []string{"최대 " + strconv.Itoa(MaxQuoteRunes) + "자", ContractVersion, `"polarity"`, "주의할 점"} {
		if !strings.Contains(p.System, want) {
			t.Errorf("English prompt lacks %q", want)
		}
	}
	for _, ex := range []string{"Did not share progress until two days before the deadline (2 times)",
		"When a deadline is near, puts off sharing progress", "Shared the checklist one day before the deadline (3 times)"} {
		if r := aiTextViolation(ex); r != "" {
			t.Errorf("English example %q is itself a judgment (%s)", ex, r)
		}
	}
	// 로캘만 있어도 따른다(CHIRON_LANG 없음): 한국어 로캘이면 한국어 지시 그대로.
	t.Setenv("CHIRON_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "ko_KR.UTF-8")
	if p, _ := BuildPrompt(testInput(), Templates{}); p.System != DefaultSystemPrompt {
		t.Error("Korean locale did not keep the Korean prompt")
	}
	t.Setenv("CHIRON_AI_LANG", "en")
	if p, _ := BuildPrompt(testInput(), Templates{}); p.System != SystemPrompt("en") {
		t.Error("CHIRON_AI_LANG=en did not switch the output language")
	}
	// 사용자가 바꾼 지시는 그대로 보낸다.
	if p, _ := BuildPrompt(testInput(), Templates{System: "내 지시"}); p.System != "내 지시" {
		t.Errorf("custom prompt changed: %q", p.System)
	}
}

// 글자 수 상한은 한국어 글자로 센다: 한글이 없는 글(영어)은 같은 뜻의 낱말 수가 되도록 두 배까지.
func TestOverLength(t *testing.T) {
	ko := strings.Repeat("가", 10)
	en := strings.Repeat("a", 20)
	if OverLength(ko, 10) || !OverLength(ko+"가", 10) {
		t.Error("Korean limit changed")
	}
	if OverLength(en, 10) || !OverLength(en+"a", 10) {
		t.Error("English limit is not twice the Korean one")
	}
	if !OverLength("⟦P1⟧ "+strings.Repeat("가", 10), 10) {
		t.Error("mixed text with Hangul is counted as Korean")
	}
}
