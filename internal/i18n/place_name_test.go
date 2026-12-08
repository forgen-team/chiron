package i18n

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Slack import screen sits under the Connections tab (/settings, titled
// "Connections" · "연결"). Server texts that send the lead there name it the same
// way as the tab: "Connections › Slack import" · "연결 › 슬랙 가져오기" — never the
// old "Settings › Slack import" (6라운드 감사 X5).
func TestSlackImportPlaceName(t *testing.T) {
	// 다른 설정 화면(질문 은행·가명 처리·CX 피드백)도 같은 탭 아래라 "Settings ›"·"설정 ›"을 쓰지 않는다(리드 결정).
	old := []string{"Settings ›", "Slack import is turned off in Settings", "token in Settings", "chosen in Settings", "설정 ›", "설정에서 슬랙", "설정에서 새 토큰", "설정에 지정"}
	for _, lang := range []string{EN, KO} {
		for k, v := range catalog(lang) {
			for _, o := range old {
				if strings.Contains(v, o) {
					t.Errorf("%s (%s) still says %q: %s", k, lang, o, v)
				}
			}
		}
	}
	for _, k := range []string{"collect.token_invalid", "collector.setup_token_hint", "collector.slack_off", "collector.token_refused"} {
		if !strings.Contains(en[k], "Connections › Slack import") {
			t.Errorf("%s (en) does not name Connections › Slack import: %s", k, en[k])
		}
		if !strings.Contains(ko[k], "연결 › 슬랙 가져오기") {
			t.Errorf("%s (ko) does not name 연결 › 슬랙 가져오기: %s", k, ko[k])
		}
	}
}

// --setup names the button the lead presses with the button's own text in the
// web dictionary (settings.slack.create_token), in both languages (X9: it said
// 'Make a collector token' while the button says "Create collector token").
func TestSetupHintNamesTheRealButton(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "shared", "i18n", "dict", "settings.ts"))
	if err != nil {
		t.Fatal(err)
	}
	var buttons []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, `"settings.slack.create_token": "`); ok {
			buttons = append(buttons, strings.TrimSuffix(rest, `",`))
		}
	}
	if len(buttons) != 2 {
		t.Fatalf("settings.slack.create_token: want en and ko, got %q", buttons)
	}
	for i, lang := range []string{EN, KO} {
		hint := catalog(lang)["collector.setup_token_hint"]
		if !strings.Contains(hint, "'"+buttons[i]+"'") {
			t.Errorf("%s: setup hint %q does not name the button %q", lang, hint, buttons[i])
		}
	}
}
