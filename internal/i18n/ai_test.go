package i18n

import (
	"strings"
	"testing"
)

// AI 출력 언어: CHIRON_AI_LANG 이 있으면 그것, 없으면 Lang()(CHIRON_LANG > LC_ALL > LC_MESSAGES > LANG > en).
func TestAILang(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{}, EN},
		{map[string]string{"CHIRON_LANG": "ko"}, KO},                         // Witems 이미지
		{map[string]string{"LANG": "ko_KR.UTF-8"}, KO},                       // 한국어 맥
		{map[string]string{"LANG": "en_US.UTF-8"}, EN},                       // 세계 OSS 사용자
		{map[string]string{"CHIRON_LANG": "ko", "CHIRON_AI_LANG": "en"}, EN}, // 화면은 한국어, AI 출력은 영어
		{map[string]string{"LANG": "en_US.UTF-8", "CHIRON_AI_LANG": "ko-KR"}, KO},
		{map[string]string{"CHIRON_LANG": "ko", "CHIRON_AI_LANG": " "}, KO},
	}
	for _, c := range cases {
		if got := AILangFrom(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: AILang = %s, want %s", c.env, got, c.want)
		}
	}
	t.Setenv(EnvAILang, "en")
	t.Setenv(EnvLang, "ko")
	if AILang() != EN || Lang() != KO {
		t.Fatal("AILang does not read the environment")
	}
}

// 한국어는 지시를 글자 하나 바꾸지 않고, 영어는 예시를 갈아 끼우고 출력 언어 줄을 붙인다.
func TestAIPrompt(t *testing.T) {
	const p = `규칙: "게으르다" 같은 말을 쓰지 않는다(최대 120자).`
	if got := AIPrompt(KO, p, `"게으르다"`, `"lazy"`); got != p {
		t.Fatalf("ko changed: %q", got)
	}
	got := AIPrompt(EN, p, `"게으르다"`, `"lazy"`, "최대 120자", "최대 240자")
	if !strings.HasPrefix(got, `규칙: "lazy" 같은 말을 쓰지 않는다(최대 240자).`) || !strings.HasSuffix(got, aiOutputRule) {
		t.Fatalf("en = %q", got)
	}
}
