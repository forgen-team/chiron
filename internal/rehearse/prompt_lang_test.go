package rehearse

import (
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
)

func langTexts() (branches, practice, coach []string, history []Line) {
	inj := testInjection()
	history = []Line{{Speaker: "me", Text: "이번 주 범위를 줄여 보자"}, {Speaker: "agent", Text: "어떤 걸 뺄까요?"}}
	branches = append([]string{"마감 전날 범위를 줄이자고 말한다"}, inj.Texts()...)
	practice = append([]string{"마감 전날 범위를 줄이자고 말한다", "이유를 묻는다", "왜요?"}, inj.Texts()...)
	practice = append(practice, history[0].Text, history[1].Text, "결제 화면은 다음 주로 미루자")
	coach = []string{"이유를 묻는다", "왜요?", "막히면 반나절은 혼자 붙잡는다", history[0].Text, history[1].Text}
	return branches, practice, coach, history
}

// ko 에서는 페르소나(갈래·연습)·코치 프롬프트가 AI 출력 언어를 넣기 전과 같다.
func TestKoreanPromptUnchanged(t *testing.T) {
	t.Setenv("CHIRON_LANG", "ko")
	t.Setenv("CHIRON_AI_LANG", "")
	b, p, c, history := langTexts()
	inj := testInjection()
	for _, tc := range []struct {
		name  string
		build func() (string, string, error)
	}{
		{"branches_ko.golden", func() (string, string, error) { return branchesPrompt("⟦P1⟧", inj, b) }},
		{"practice_ko.golden", func() (string, string, error) { return practicePrompt("⟦P1⟧", inj, history, p) }},
		{"coach_ko.golden", func() (string, string, error) { return coachPrompt("⟦P1⟧", 1, history, c) }},
	} {
		sys, user, err := tc.build()
		if err != nil {
			t.Fatal(err)
		}
		checkGolden(t, tc.name, "[system]\n"+sys+"\n\n[user]\n"+user)
	}
}

// en: 페르소나(갈래·연습)·코치 지시에 출력 언어 줄을 붙이고 글 길이 상한을 영어 기준(두 배)으로 바꾼다.
// 서버 검사(OverLength)도 같은 상한을 쓴다.
func TestEnglishPrompt(t *testing.T) {
	t.Setenv("CHIRON_LANG", "en")
	t.Setenv("CHIRON_AI_LANG", "")
	b, p, c, history := langTexts()
	inj := testInjection()
	for _, tc := range []struct {
		name   string
		build  func() (string, string, error)
		limits []int
	}{
		{"branches", func() (string, string, error) { return branchesPrompt("⟦P1⟧", inj, b) }, []int{MaxSummaryRunes, MaxReplyRunes}},
		{"practice", func() (string, string, error) { return practicePrompt("⟦P1⟧", inj, history, p) }, []int{MaxReplyRunes}},
		{"coach", func() (string, string, error) { return coachPrompt("⟦P1⟧", 1, history, c) }, []int{MaxCommentRunes}},
	} {
		sys, _, err := tc.build()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sys, "출력 언어") {
			t.Errorf("%s: no output-language rule", tc.name)
		}
		for _, n := range tc.limits {
			if !strings.Contains(sys, "최대 "+strconv.Itoa(2*n)+"자") || strings.Contains(sys, "최대 "+strconv.Itoa(n)+"자") {
				t.Errorf("%s: limit %d not doubled:\n%s", tc.name, n, sys)
			}
		}
		if f, err := pseudo.Check(sys, pseudo.Dict{}); err != nil || len(f) != 0 {
			t.Errorf("%s: English prompt would be held: %+v %v", tc.name, f, err)
		}
	}
	line := strings.Repeat("Can we move payments? ", 30) // 660 runes, no Hangul
	if got, err := ParsePractice(`{"reply":"`+line+`"}`, nil); err != nil || got == "" {
		t.Errorf("an English reply within the doubled limit was dropped: %v", err)
	}
}
