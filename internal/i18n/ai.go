package i18n

import (
	"os"
	"strings"
)

// EnvAILang names the variable that picks the language the AI writes its
// output in (summaries, sentences, replies). Unset, it follows Lang().
const EnvAILang = "CHIRON_AI_LANG"

// AILang is the AI output language for this process: AILangFrom(os.Getenv).
func AILang() string { return AILangFrom(os.Getenv) }

// AILangFrom picks the AI output language: CHIRON_AI_LANG when set (ko… is
// Korean, anything else English), else LangFrom — so the Witems image
// (CHIRON_LANG=ko) and a Korean Mac keep Korean output.
func AILangFrom(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv(EnvAILang)); v != "" {
		return pick(v)
	}
	return LangFrom(getenv)
}

// aiOutputRule is the output-language line added to an AI instruction for
// English. The instructions themselves stay in Korean (the model follows them
// either way); only this line and the example phrases change.
const aiOutputRule = `출력 언어: 사람이 읽는 글 값(문장·요약·설명·대답)은 모두 영어(English)로 쓴다. ` +
	`JSON 의 key·정해진 값(enum)·ref·토큰(⟦P3⟧)은 그대로 두고, quote 는 원문을 글자 그대로 복사한다(번역하지 않는다). ` +
	`위 금지 규칙은 영어 표현에도 똑같이 적용된다: 감정 판정("frustrated", "burned out"), 성격 단정("lazy", "diligent"), ` +
	`성격 유형 라벨("introvert"), 진단명을 쓰지 않고, 관찰된 말·행동과 그 때·횟수("2 times")로만 쓴다. ` +
	`팀원의 성별을 짐작하지 않는다: he·she·him·her·his·himself·herself 를 쓰지 않고 they·them·their·themselves 나 이름 토큰(⟦P3⟧)을 쓴다. ` +
	`they 를 주어로 쓰면 동사도 they 에 맞춘다("they watch … and fix", "they've been"). 사람이 둘 이상 나오면 대명사 대신 이름 토큰으로 구분한다.`

// AIPrompt returns a fixed (Korean) AI instruction for lang. For Korean it is
// returned unchanged, byte for byte. For English the Korean example phrases
// are swapped by pairs (old, new, old, new …) and the output-language rule is
// appended. Each package's tests check that every old phrase is in its prompt.
func AIPrompt(lang, prompt string, pairs ...string) string {
	if lang == KO {
		return prompt
	}
	if len(pairs) > 0 {
		prompt = strings.NewReplacer(pairs...).Replace(prompt)
	}
	return prompt + "\n\n" + aiOutputRule
}
