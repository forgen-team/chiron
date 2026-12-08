package extract

import (
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/i18n"
)

// LatinLengthFactor: a sentence limit is counted in Korean characters. The
// same sentence in English takes about twice as many characters, so text
// without any Hangul may be this many times longer (oss A2: 글자 수 상한을
// 영어에서도 같은 뜻으로). Korean text is measured exactly as before.
const LatinLengthFactor = 2

// OverLength reports whether a model-written sentence is longer than max
// Korean characters (LatinLengthFactor × max runes for text without Hangul).
func OverLength(s string, max int) bool {
	if !hasHangul(s) {
		max *= LatinLengthFactor
	}
	return utf8.RuneCountInString(s) > max
}

func hasHangul(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// LimitPair is the AIPrompt pair that states a sentence limit for English
// ("최대 160자" → "최대 320자"), so the prompt and OverLength agree.
func LimitPair(max int) []string {
	return []string{"최대 " + strconv.Itoa(max) + "자", "최대 " + strconv.Itoa(max*LatinLengthFactor) + "자"}
}

// enExamples swaps the Korean example phrases of DefaultSystemPrompt for
// English behaviour descriptions when the output language is English. The
// quote limit (copied from the note as written) is not doubled.
var enExamples = []string{
	`"불안해 보였다"가 아니라`, `"seemed anxious"가 아니라`,
	`"~할 때 ~한다" 형태로`, `"When …, <does> …" 형태로`,
	`("~한 사람이다")`, `("is a … person")`,
	`("지쳐 보인다", "번아웃 같다", "무기력하다", "의욕이 떨어진 것 같다")`, `("looks exhausted", "seems burned out", "is apathetic", "seems demotivated")`,
	`behavior "마감 이틀 전까지 진행 상황을 공유하지 않음", proposed_statement "마감이 가까울 때 진행 상황 공유가 늦어진 일이 2번 있었다"`,
	`behavior "Did not share progress until two days before the deadline (2 times)", proposed_statement "When a deadline was near, shared progress late (2 times)"`,
	`횟수·때 없이 "~한다"로 끝내지 않는다`, `횟수·때 없이 "When …, <does> …"로 끝내지 않는다`,
	`(예: "장애 대응이 2번 끼어든 스프린트에서 티켓 3개 중 1개를 끝냈다")`, `(예: "In a sprint with two incident interruptions, finished 1 of 3 tickets")`,
	`"마감 하루 전에 체크리스트를 공유함 3회"`, `"Shared the checklist one day before the deadline (3 times)"`,
	`감정 판정("무기력하다", "좌절했다"), 성격·태도 단정("게으르다", "무책임하다", "성실하다", "꼼꼼하다")`,
	`감정 판정("apathetic", "frustrated"), 성격·태도 단정("lazy", "irresponsible", "diligent", "meticulous")`,
	`"'지쳤다'고 말함"`, `"Said 'I'm exhausted'"`,
	`("마감이 바뀌어서", "장애 대응 때문에", "긴급 버그가 끼어들어서")`, `("the deadline moved", "because of the incident", "an urgent bug came in")`,
	`situation "장애 대응이 2번 끼어든 스프린트"`, `situation "A sprint with two incident interruptions"`,
	`("계속 미룬다", "늘 늦는다")`, `("keeps putting it off", "is always late")`,
	`("'완벽하게 만들고 싶다'고 말하며 제출을 미룬다" 대신`, `("Puts off submitting, saying 'I want it perfect'" 대신`,
}

// SystemPrompt is the extraction instruction for lang (i18n.AILang by
// default): DefaultSystemPrompt itself for Korean, English examples and the
// output-language rule otherwise.
func SystemPrompt(lang string) string {
	return i18n.AIPrompt(lang, DefaultSystemPrompt, enExamples...)
}
