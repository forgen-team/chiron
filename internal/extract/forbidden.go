package extract

import (
	"regexp"
	"strings"
)

// Forbidden-term lists (서버 검증 "금지어 검사", 성격 라벨·감정 추론).
// 영어 짝은 forbidden_en.go 에 있고, 두 언어 목록은 출력 언어와 상관없이 늘 함께 검사한다.
// [추정] 문서는 범주(성격 유형 라벨·진단명·감정 판정)만 정했고 낱말 목록은 없다.
// 아래 목록은 그 범주의 흔한 표현이며, 첫 검증에서 걸린 사례로 늘리거나 줄인다.
var (
	// 성격 유형 라벨. MBTI 네 글자 코드는 정규식으로 따로 본다.
	labelTerms = []string{
		"mbti", "disc 유형", "disc유형", "disc 검사", "big five", "big5", "빅파이브", "빅 파이브",
		"에니어그램", "enneagram", "내향형", "외향형", "사고형", "감정형", "혈액형",
	}
	mbtiCode = regexp.MustCompile(`(?i)\b[ie][ns][tf][jp](-[at])?\b`)

	// 진단명(정신건강·발달). 인용에 있으면 민감(health)으로 돌린다.
	diagnosisTerms = []string{
		"adhd", "ptsd", "우울증", "공황장애", "공황 장애", "불안장애", "불안 장애", "조울증", "양극성",
		"자폐", "아스퍼거", "강박증", "강박장애", "인격장애", "성격장애", "경계성",
		"사이코패스", "소시오패스", "나르시시스트", "나르시시즘",
	}

	// AI 가 쓴 문장 안의 감정·심리 상태 판정(지시 4, 감정 추론).
	emotionTerms = []string{
		"불안해", "불안감", "초조", "화가 나", "화가 났", "화난", "분노", "짜증", "우울", "속상", "서운",
		"좌절", "두려", "겁먹", "겁을 먹", "긴장한", "긴장해", "감정적", "위축",
		// "예민한 이슈·고객"(일의 성질)은 행동 서술이라 남기고, 사람에게 붙는 꼴만 막는다.
		"예민해", "예민하다", "예민한 편", "예민하게 반응",
		"스트레스를 받", "스트레스 받", "의욕이 없", "지쳐 보", "힘들어 보", "기분이 상", "기분이 나빠",
		// [추정] 2026-11-26 판단 점검 검증에서 통과한 표현을 어간 단위로 보강. 그 자체로 감정 판정인 어간만 둔다.
		"화가 난", "화난 듯", "슬퍼", "슬픈", "무기력", "피곤해 보", "피곤해하", "서러", "울적", "낙담", "실망한", "실망해",
	}

	// emotionGuess 는 뜻이 넓어 낱말만으로는 오탐이 큰 어간(예: '걱정 없이', '불편한 점')을
	// 추측 꼴("~해 보인다", "~한 듯", "~한 것 같다")과 묶어 잡는다.
	// [추정] 관찰된 말 인용("걱정된다고 말함")은 추측 꼴이 아니라 남고, AI 의 추측 판정만 걸린다.
	emotionGuess = regexp.MustCompile(`(걱정|피곤|지쳐|지친|답답|힘들|불편|부담스러|당황|외로|불안|초조|긴장|짜증|서운|속상|기뻐|기쁜|신나|행복)[가-힣]{0,4}\s*(보인다|보임|보였|보여|보이|듯|것\s*같)`)

	// 성격·태도를 단정하는 말("행동 근거로만" — 강점·주의할 점 양쪽에 똑같이).
	// "마감 이틀 전까지 공유하지 않음 2회"·"마감 하루 전에 체크리스트를 공유함 3회"는 행동 서술이라 남고,
	// "게으르다"·"무책임하다"와 "성실하다"·"꼼꼼하다"·"책임감 있다"는 막는다.
	// [추정] 흔한 성격 형용사의 어간. 첫 검증에서 걸린 사례로 늘리거나 줄인다.
	// "긍정적인 피드백"처럼 일의 성질을 말하는 낱말은 넣지 않는다.
	traitTerms = []string{
		// 부정 단정
		"게으르", "게을러", "게으름", "나태", "태만", "무책임", "책임감이 없", "책임감 없", "불성실", "성의가 없", "성의 없",
		"이기적", "자기중심적", "무능", "능력이 없", "고집이 세", "고집스러", "소극적", "수동적", "산만", "덜렁",
		"끈기가 없", "의지가 약", "의지가 없", "열정이 없", "눈치가 없", "눈치 없", "독단적",
		// 긍정 단정(2026-11-28 리드 결정: 강점도 행동 서술로만)
		"성실", "꼼꼼", "책임감 있", "책임감이 있", "책임감이 강", "책임감 강", "부지런", "적극적", "능동적", "주도적",
		"열정적", "열정이 있", "열정이 넘", "의욕적", "의욕이 넘", "믿음직", "듬직", "유능", "똑똑", "배려심",
		"끈기가 있", "끈기 있", "끈기가 강", "리더십이 있", "리더십 있", "리더십이 뛰어", "협조적", "센스가 있", "센스 있",
	}

	// reported 는 팀원이 스스로 한 말을 옮긴 부분이다: 따옴표 안, 또는 "~다고 말함" 꼴.
	// [추정] 행동 서술("'지쳤다'고 말함", "힘들다고 말함")은 관찰된 말이라 감정·성격 검사에서 뺀다.
	// 라벨·진단명은 옮긴 말이어도 AI 문장에 남기지 않는다(인용은 민감 health 로 따로 다룬다).
	// 곧은 홑따옴표는 영어 아포스트로피("didn't", "Sarah's")와 같은 글자라, 앞뒤에 영문자·숫자가 붙지 않은
	// 것만 따옴표로 본다(안의 "I'm" 같은 아포스트로피는 그대로 둔다). 안 그러면 "He's lazy and didn't"의
	// 두 아포스트로피 사이가 옮긴 말로 빠져 금지어가 새어 나간다.
	reportedQuoted = regexp.MustCompile(`(?:^|[^A-Za-z0-9])'(?:[^']|'[A-Za-z])*'(?:$|[^A-Za-z0-9])|"[^"]*"|‘[^’]*’|“[^”]*”|「[^」]*」|『[^』]*』`)
	reportedSpeech = regexp.MustCompile(`[^\s'"‘’“”「」]*(?:다|라|냐|자)고\s*(?:말|했|함|답|얘기|이야기|썼|씀|전했|전함)`)

	// 팀장이 쓴 감정·상태 평가(정책 3 감정 자동 판정 금지). 팀장 평가 인용(user_assessment)에
	// 이 낱말이 있으면 상태 후보로 올리지 않는다 — 본인 말(self_report)은 그대로 둔다.
	// [추정] 비평 표본("많이 지쳐 보이고"·"의욕이 떨어진 것 같다"·"요즘 번아웃 같다"·"무기력하다")과 같은 꼴의 어간.
	assessmentTerms = []string{
		"번아웃", "탈진", "지쳐", "지친", "지쳤", "무기력", "의욕이 떨어", "의욕이 없", "의욕 저하", "의욕을 잃", "의욕이 줄",
		"기운이 없", "힘이 없", "열정이 식", "멘탈", "우울", "침울", "축 처", "예민", "날카로", "불안", "초조", "짜증",
		"화가", "화난", "기분이", "스트레스", "힘들어 보", "힘들어하", "버거워 보", "버거워하", "피곤해 보", "피곤해하",
	}

	// 해명·외부 요인: 팀원이 일이 늦거나 어긋난 까닭으로 든 말. 그 일의 사정이지 성향 근거가 아니라
	// 주의할 점(caution)으로 쌓지 않는다. 팀원이 한 말(said)에만 쓴다 — 팀장이 본 행동("일정이 바뀌어도 먼저
	// 알려 주지 않음 2회")은 해명이 아니다.
	// [추정] 흔한 까닭 표현. 첫 검증에서 걸린 사례로 늘리거나 줄인다.
	externalCauseTerms = []string{
		"때문", "탓", "바람에", "끼어들", "끼어서", "끼었", "바뀌어서", "바뀌었", "바뀐 탓", "변경되어", "변경돼서", "변경됐",
		"장애 대응", "장애가 나", "긴급", "급한 일", "급한 건", "다른 팀", "요청이 들어와", "요청이 와서", "사정", "이유로", "이유는",
	}

	// 사람 전체를 단정하는 표현(가설 문장 규칙).
	totalizingTerms = []string{
		"사람이다", "사람임", "사람이에요", "사람입니다", "성격", "타입이다", "유형이다", "기질",
	}
)

func containsAny(lower string, terms []string) bool {
	for _, t := range terms {
		if strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

// The checks below are the only ones, and each reads the Korean and the
// English lists together (forbidden_en.go): which language the model was
// told to write in does not matter.

func hasLabel(s string) bool {
	return containsAny(strings.ToLower(s), labelTerms) || mbtiCode.MatchString(s) || labelEN.MatchString(s)
}

func hasDiagnosis(s string) bool {
	return containsAny(strings.ToLower(s), diagnosisTerms) || diagnosisEN.MatchString(s)
}

// withoutReported drops what the member was reported to have said (quoted,
// "~다고 말함", "said she was …"), so only the model's own description is judged.
// The quote pattern runs twice: one match takes the space after it, which the
// next quote ("'a' 'b'") needs as its start.
func withoutReported(s string) string {
	s = reportedQuoted.ReplaceAllString(reportedQuoted.ReplaceAllString(s, " "), " ")
	return reportedSpeechEN.ReplaceAllString(reportedSpeech.ReplaceAllString(s, " "), " ")
}

// aiTextViolation returns why a model-written field (situation, behavior,
// proposed_statement) must be cleared, or "" when it may stay.
//
// 경계("행동 근거로만"): 관찰된 행동 서술은 강점이든 주의할 점이든
// 통과하고("마감 이틀 전까지 공유하지 않음 2회"), 감정 판정("무기력하다")·성격 단정
// ("게으르다")·진단명("우울증")·성격 유형 라벨은 계속 막는다. 팀원이 한 말을 옮긴
// 부분은 감정·성격 검사에서 빼지만 라벨·진단명 검사에서는 빼지 않는다.
func aiTextViolation(s string) Reason {
	own := withoutReported(s)
	lower := strings.ToLower(own)
	switch {
	case hasLabel(s):
		return ReasonForbiddenLabel
	case hasDiagnosis(s):
		return ReasonForbiddenDiagnosis
	case containsAny(lower, emotionTerms) || emotionGuess.MatchString(own) || hasEmotionEN(own):
		return ReasonEmotionJudgment
	case containsAny(lower, traitTerms) || hasTraitEN(own):
		return ReasonTraitJudgment
	case containsAny(lower, totalizingTerms) || totalizingEN.MatchString(own):
		return ReasonTotalizing
	}
	return ""
}

// hasEmotionAssessment reports a 팀장 평가 quote that judges feelings or state
// ("번아웃 같다", "많이 지쳐 보이고") rather than recording what was seen.
func hasEmotionAssessment(quote string) bool {
	lower := strings.ToLower(quote)
	return containsAny(lower, assessmentTerms) || containsAny(lower, emotionTerms) || emotionGuess.MatchString(quote) ||
		assessmentEN.MatchString(quote) || hasEmotionEN(quote)
}

// isExplanation reports a member's explanation of a delay or slip by an outside
// cause ("본인은 긴급 버그 2건이 끼어들었다고 함") — said evidence only.
func isExplanation(mode, quote, behavior string) bool {
	if mode != ModeSaid {
		return false
	}
	return containsAny(quote, externalCauseTerms) || containsAny(behavior, externalCauseTerms) ||
		externalCauseEN.MatchString(quote) || externalCauseEN.MatchString(behavior)
}
