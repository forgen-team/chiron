package i18n

import (
	"strings"
	"testing"
)

// 요즘 변화(슬랙 글의 변화·22시 이후·주말)의 문구는 관찰만 쓴다: 감정·상태를 단정하는 말 금지.
var feelingWords = []string{"지쳤", "지친", "힘들", "스트레스", "우울", "화났", "화가", "번아웃", "불안", "속상", "기분", "의욕",
	"tired", "stress", "angry", "upset", "burnout", "burned out", "depress", "anxious", "unhappy", "mood", "exhaust"}

var latelyPrefixes = []string{
	"screen.lately.", "screen.persona.purpose_tone_", "screen.persona.purpose_posts_drop", "screen.persona.purpose_reply_slower",
	"screen.persona.purpose_late_night", "screen.persona.purpose_weekend", "screen.signal.next.ask_lately",
}

var latelyRules = []string{"tone_shorter", "tone_plainer", "posts_drop", "reply_slower", "late_night", "weekend"}

func TestLatelyTextHasNoFeelingWords(t *testing.T) {
	for _, lang := range []string{"ko", "en"} {
		n := 0
		for key, text := range catalog(lang) {
			hit := false
			for _, p := range latelyPrefixes {
				hit = hit || strings.HasPrefix(key, p)
			}
			for _, r := range latelyRules {
				hit = hit || key == "screen.signal."+r || key == "screen.signal.title."+r || key == "screen.signal.line."+r
			}
			if !hit {
				continue
			}
			n++
			low := strings.ToLower(text)
			for _, w := range feelingWords {
				if strings.Contains(low, w) {
					t.Errorf("%s %s: %q has %q", lang, key, text, w)
				}
			}
		}
		if n < 45 { // 행 값 문구 대신 문장 6개(12-03 요즘 변화 재설계)
			t.Errorf("%s: only %d 요즘 변화 keys checked", lang, n)
		}
	}
}
