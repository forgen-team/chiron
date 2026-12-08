package judgecheck

import (
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/extract"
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

// en: 설명 길이 상한만 바꾸고(인용 상한 200자는 그대로 — 원문 복사) 출력 언어 줄을 붙인다.
func TestEnglishPrompt(t *testing.T) {
	t.Setenv("CHIRON_LANG", "en")
	t.Setenv("CHIRON_AI_LANG", "")
	p, err := BuildPrompt(testInput())
	if err != nil {
		t.Fatal(err)
	}
	if p.System != SystemPrompt("en") || !strings.Contains(p.System, "최대 "+strconv.Itoa(2*MaxReasonRunes)+"자") ||
		!strings.Contains(p.System, "최대 "+strconv.Itoa(extract.MaxQuoteRunes)+"자") || !strings.Contains(p.System, "출력 언어") {
		t.Fatalf("English prompt:\n%s", p.System)
	}
	if f, err := pseudo.Check(p.System, pseudo.Dict{Exceptions: []string{"Big Five"}}); err != nil || len(f) != 0 {
		t.Errorf("English prompt would be held: %+v %v", f, err)
	}
	reason := strings.Repeat("Wrote that progress comes first. ", 6) // 198 runes, no Hangul
	if got, adj := cleanReason(&reason); got == "" || len(adj) != 0 {
		t.Errorf("an English reason within the doubled limit was cleared: %+v", adj)
	}
}
