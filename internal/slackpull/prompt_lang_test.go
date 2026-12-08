package slackpull

import (
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/extract"
)

// ko 에서는 슬랙 추출 지시가 AI 출력 언어를 넣기 전과 같다. en 이면 추출 지시의 영어판 + 슬랙 지시.
func TestKoreanPromptUnchanged(t *testing.T) {
	t.Setenv("CHIRON_LANG", "ko")
	t.Setenv("CHIRON_AI_LANG", "")
	checkGolden(t, "system_ko.golden", systemPrompt())
	t.Setenv("CHIRON_LANG", "en")
	if got := systemPrompt(); got != extract.SystemPrompt("en")+slackNote || !strings.Contains(got, "출력 언어") {
		t.Fatalf("English slack prompt:\n%s", got)
	}
}
