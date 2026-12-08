package extract

import (
	"regexp"
	"strings"
)

// English pairs of the forbidden-term lists in forbidden.go (same categories,
// same boundary: an observed behaviour may stay, an emotion or personality
// judgment may not — for strengths and cautions alike).
//
// 두 언어 목록은 출력 언어(i18n.AILang)와 상관없이 늘 둘 다 검사한다. AI 는 지시와 다른 언어로 쓰거나
// 두 언어를 섞어 쓸 수 있고, 팀장 기록·슬랙 글도 어느 언어든 될 수 있다. 그래서 검사 함수(hasLabel·
// hasDiagnosis·aiTextViolation·hasEmotionAssessment·isExplanation)는 하나이고, 언제나 한국어 목록과
// 영어 목록을 함께 본다(TestBothLanguagesAlwaysChecked).
//
// 영어는 낱말 경계(\b)로 찾고 굴절(-ed/-ing/-s, -ly)을 목록에 적는다. 사람에게 붙는 꼴("anxious about
// the deadline", "is too sensitive")은 막고, 일의 성질을 말하는 꼴("a sensitive customer issue",
// "positive feedback")은 남긴다 — 한국어의 "예민한 이슈" 예외와 같은 생각.
// [추정] 흔한 표현의 목록이다. 첫 검증에서 걸린 사례로 늘리거나 줄인다.

// enTerms compiles alternatives into one case-insensitive pattern bounded by \b.
func enTerms(alts ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)\b`)
}

// enPerson is who an English sentence can be about: a pronoun, a pseudonym token, or a role word.
const enPerson = `(?:he|she|they|⟦[A-Z]+[0-9]*⟧|(?:the )?(?:member|teammate|engineer|developer|person))`

// enSpeaker is the subject of reported speech ("said she was …").
const enSpeaker = `(?:she|he|they|i|we|⟦[A-Z]+[0-9]*⟧)`

var (
	// 성격 유형 라벨(labelTerms 짝). MBTI 네 글자 코드는 mbtiCode 가 본다.
	labelEN = enTerms(
		`mbti`, `myers[- ]?briggs`, `big (?:five|5)`, `five[- ]factor`, `ocean (?:model|traits?|scores?)`,
		`disc (?:profiles?|types?|styles?|assessments?|tests?|results?)`, `enneagram`, `[1-9]w[1-9]`,
		`introvert(?:s|ed)?`, `extrovert(?:s|ed)?`, `extravert(?:s|ed)?`, `ambiverts?`, `introversion`, `extroversion`, `extraversion`,
		`type[- ][ab] (?:personality|person|type)`, `personality types?`, `blood types?`,
		`(?:thinking|feeling|judging|perceiving|sensing|intuitive) types?`, `strengthsfinder`, `cliftonstrengths`,
	)

	// 진단명(diagnosisTerms 짝). 인용에 있으면 민감(health)으로 돌린다.
	diagnosisEN = enTerms(
		`adhd`, `ptsd`, `ocd`, `obsessive[- ]compulsive`, `depression`, `depressive`, `clinically depressed`,
		`anxiety disorders?`, `generali[sz]ed anxiety`, `social anxiety`, `panic disorders?`, `panic attacks?`,
		`bipolar`, `manic[- ]depressive`, `autism`, `autistic`, `on the (?:autism )?spectrum`, `asperger'?s?`,
		`personality disorders?`, `borderline personality`, `bpd`, `narcissis(?:t|ts|tic|m)`, `npd`,
		`psychopath(?:s|ic|y)?`, `sociopath(?:s|ic|y)?`, `schizophreni(?:a|c)`, `psychotic`, `psychosis`,
		`dyslexi(?:a|c)`, `dyspraxi(?:a|c)`, `tourette'?s?`, `eating disorders?`, `anorexi(?:a|c)`, `bulimi(?:a|c)`,
		`mental (?:illness(?:es)?|disorders?|health (?:issues?|conditions?|problems?))`, `mentally ill`, `neurodivergent`,
	)

	// AI 가 쓴 문장 안의 감정·심리 상태 판정(emotionTerms 짝). 그 자체로 감정 판정인 낱말만 둔다.
	emotionEN = enTerms(
		`frustrat(?:ed|ion|ions|ing)`, `angry`, `angrily`, `anger`, `furious`, `mad at`, `irritat(?:ed|ion|able)`, `annoyed`, `annoyance`,
		`upset`, `anxious(?:ly)?`, `anxiety`, `nervous(?:ly|ness)?`, `worried`, `scared`, `afraid`, `fearful`,
		`panick(?:ed|ing|y)`, `freak(?:ed|ing) out`, `stressed(?: out)?`, `under (?:a lot of |so much |heavy |great |much )?stress`,
		`demotivat(?:ed|ion)`, `unmotivated`, `(?:lost|losing|lacks?|lacking|lacked|no|low) (?:of )?motivation`,
		`burn(?:ed|t|ing)[- ]?out`, `burnout`, `(?:is|was|were|are|felt|feels|got|gets) (?:a bit |very |so |really )?sad`, `sad (?:about|that|after|when|because|to)`, `sadness`,
		`(?:feel(?:s|ing)?|felt|seems?|seemed) down`, `unhappy`, `depressed`, `discouraged`, `disheartened`, `dejected`,
		`demorali[sz]ed`, `hopeless`, `helpless`, `apath(?:etic|y)`, `listless`, `lethargic`, `disappointed`,
		`resent(?:ful|ment)`, `bitter(?:ness)?`, `offended`, `hurt feelings`, `(?:his|her|their) feelings (?:were|are|got) hurt`,
		`lonely`, `loneliness`, `embarrass(?:ed|ment)`, `ashamed`, `humiliated`, `jealous(?:y)?`, `envious`, `insecure`, `insecurity`,
		`overwhelmed`, `intimidated`, `emotional(?:ly)?`, `moody`, `grumpy`, `cranky`, `sulk(?:y|ing|ed|s)?`, `pout(?:ing|ed|s)`,
		`bad mood`, `lost (?:his|her|their|my) temper`, `fed up`, `on edge`, `low morale`,
		// "a sensitive customer issue"(일의 성질)는 남기고, 사람에게 붙는 꼴만 막는다.
		`(?:too|overly|very|so|easily|quite|a bit) sensitive`, `oversensitive`, `hypersensitive`, `thin[- ]skinned`, `touchy`,
		`sensitive (?:to|about) (?:feedback|criticism|comments?|reviews?|being|it|this|that)`,
		`(?:got|gets|getting|became|becomes|becoming|was|were|is|are|seemed|seems) (?:a bit |very |quite |so |really )?defensive`,
	)

	// emotionGuessEN 은 emotionGuess 짝: 뜻이 넓은 낱말("tired", "happy")을 추측 꼴(seems/looks/appears/
	// sounds/feels …, "must be …", "probably …")과 묶어 잡는다. 관찰된 말을 옮긴 것("said she was tired")은
	// withoutReported 가 먼저 뺀다.
	emotionGuessEN = regexp.MustCompile(`(?i)\b(?:seem(?:s|ed|ing)?|look(?:s|ed|ing)?|appear(?:s|ed|ing)?|sound(?:s|ed|ing)?|feel(?:s|ing)?|felt|` +
		`must (?:be|have been|feel|have felt)|probably|likely|clearly|visibly|obviously|apparently)\s+(?:[a-z'’-]+\s+){0,2}?` +
		`(?:tired|exhausted|drained|worn[- ]out|struggling|uncomfortable|uneasy|confused|hurt|tense|withdrawn|bored|happy|excited|` +
		`glad|pleased|relieved|thrilled|calm|relaxed|overwhelmed|stressed|worried|nervous|anxious|upset|frustrated|annoyed|irritated|angry|` +
		`sad|discouraged|unmotivated|demotivated|motivated|energi[sz]ed|energetic|enthusiastic|eager|burned out|burnt out|defensive|sensitive|` +
		`scared|afraid|hesitant|reluctant|unsure|insecure|unhappy|depressed|lonely|embarrassed|ashamed|low on energy)\b` +
		`|\bmust (?:be|have been) (?:hard|tough|difficult|rough) (?:on|for)\b`)

	// feelSubjectEN: "she feels …", "⟦P3⟧ felt …" — what a person feels is the model's guess, whatever follows.
	feelSubjectEN = regexp.MustCompile(`(?i)\b` + enPerson + `\s+(?:feels|felt|is feeling|was feeling|seems to feel|must feel)\b`)

	// 성격·태도 단정(traitTerms 짝): 부정 단정과 긍정 단정을 똑같이 막는다(강점도 행동 서술로만).
	traitEN = enTerms(
		// 부정 단정
		`laz(?:y|ier|iest|ily|iness)`, `slackers?`, `slacking off`, `irresponsib(?:le|ly|ility)`, `careless(?:ly|ness)?`, `sloppy`, `sloppily`, `sloppiness`,
		`selfish(?:ly|ness)?`, `self[- ]cent(?:ered|red)`, `egotistic(?:al)?`, `egocentric`, `arrogan(?:t|ce|tly)`,
		`incompeten(?:t|ce|tly)`, `incapable`, `inept`, `passiv(?:e|ely|ity)`, `passive[- ]aggressive`,
		`stubborn(?:ly|ness)?`, `obstinate`, `headstrong`, `pig[- ]headed`, `unreliab(?:le|ility)`, `undependable`, `untrustworthy`,
		`disorgani[sz]ed`, `scatter[- ]?brained`, `absent[- ]minded`, `forgetful`, `easily distracted`, `distractible`, `unfocused`,
		`lack(?:s|ed|ing)?(?: of| any| a)? (?:focus|drive|grit|commitment|initiative|perseverance|willpower|discipline|ownership|accountability|tact|passion|ambition)`,
		`no (?:initiative|passion|ambition|drive)`, `unambitious`, `weak[- ]willed`, `spineless`, `half[- ]hearted(?:ly)?`, `indifferent`,
		`negligen(?:t|ce)`, `unprofessional`, `immature`, `uncooperative`, `inconsiderate`, `tactless`, `clueless`, `socially awkward`,
		`rude(?:ly|ness)?`, `bossy`, `domineering`, `dictatorial`, `autocratic`, `high[- ]handed`,
		`(?:bad|poor|negative) attitude`, `attitude problem`, `(?:hard|difficult) to work with`,
		// 긍정 단정(2026-11-28 리드 결정: 강점도 행동 서술로만)
		`diligen(?:t|tly|ce)`, `meticulous(?:ly|ness)?`, `conscientious(?:ly|ness)?`, `thorough(?:ly|ness)?`, `hard[- ]?working`, `hard workers?`,
		`industrious`, `sincere(?:ly)?`, `earnest(?:ly)?`, `proactive(?:ly)?`, `self[- ]starters?`, `self[- ]motivated`,
		`(?:highly|very|really|so) motivated`, `go[- ]getters?`, `passionate(?:ly)?`, `(?:has|have|had|shows?|showed|full of) (?:a )?(?:lot of )?passion`,
		`enthusiastic(?:ally)?`, `reliab(?:le|ly)`, `dependab(?:le|ly)`, `trustworthy`, `responsibly`,
		`(?:strong |great |good )?sense of responsibility`, `intelligent`, `clever`, `brilliant`, `talented`, `gifted`, `competent`,
		`detail[- ]oriented`, `cooperative`, `considerate`, `caring`, `empathetic`, `kind[- ]hearted`,
		`(?:natural|born|strong|good|great) leader`, `(?:strong|great|good|natural) leadership`, `(?:has|have|shows?|showed) leadership`,
		`tenacious`, `persevering`, `perseverance`, `punctual`, `team player`, `(?:good|great|positive) attitude`,
		`(?:good|great|strong) work ethic`, `humble`,
	)

	// enTraitFollow: trait words that the next word turns into something else
	// ("responsible for the API" is a role, "smart pointer" a thing). Any other
	// next word, or none, is a personality judgment.
	enTraitFollow   = regexp.MustCompile(`(?i)\b(responsible|smart(?:er|est)?)\b(?:\s+([a-z]+))?`)
	enFollowAllowed = map[string]map[string]bool{
		"responsible": {"for": true},
		"smart": {"pointer": true, "pointers": true, "contract": true, "contracts": true, "card": true, "cards": true, "phone": true,
			"phones": true, "watch": true, "home": true, "tv": true, "device": true, "devices": true, "lock": true, "search": true,
			"reply": true, "replies": true, "compose": true, "suggestions": true, "defaults": true, "quotes": true, "folder": true, "folders": true},
	}

	// 사람 전체를 단정하는 표현(totalizingTerms 짝).
	totalizingEN = enTerms(
		`(?:is|was|are|were|being)\s+(?:a|an|the)\s+(?:[a-z-]+\s+){0,2}?(?:person|guy|individual|kind of person|type of person|sort of person)`,
		`(?:that|the|this) (?:kind|type|sort) of (?:person|guy|engineer|developer|teammate)`,
		`personality`, `personalities`, `temperament`, `by nature`, `(?:his|her|their) nature`, `character flaws?`,
	)

	// reportedSpeechEN 은 reportedSpeech 짝: 팀원이 한 말을 옮긴 "said (that) …", "wrote …", "told me …".
	// 한국어("~다고 말함")처럼 옮긴 말의 첫 서술어까지만 뺀다: 말하는 동사 + (that | 주어) + (be 동사) + 낱말 하나
	// ("said she was tired" → 전부, "about the deadline" 은 그대로 검사). 주어도 that 도 없으면("wrote sloppy
	// code") 옮긴 말로 보지 않는다. 따옴표 안은 reportedQuoted 가 뺀다.
	// [추정] "said that the reviews made her anxious" 처럼 서술어가 멀면 남은 부분이 걸린다 — 덜 막는 쪽이 아니라 더 막는 쪽이다.
	reportedSpeechEN = regexp.MustCompile(`(?i)\b(?:said|says|saying|told (?:me|us|him|her|them|the team|everyone|⟦[A-Z]+[0-9]*⟧)|tells (?:me|us)|` +
		`wrote|writes|mentioned|stated|explained|reported|admitted|shared|replied|answered|complained|claimed)` +
		`(?:\s+that(?:\s+` + enSpeaker + `)?|\s+` + enSpeaker + `)(?:\s*(?:'s|'m|'re|’s|’m|’re))?` +
		`(?:\s+(?:is|was|are|were|am|feels|felt|had been|has been|have been|got|gets|getting|being|been|seemed|seems))?` +
		`(?:\s+(?:a bit|a little|very|so|really|quite|too|kind of|pretty|extremely|completely|totally|feeling))?\s+[\p{L}’'-]+`)

	// 팀장 평가 감정어(assessmentTerms 짝): 팀장 평가 인용(user_assessment)에 있으면 상태 후보로 올리지 않는다.
	assessmentEN = enTerms(
		`burn(?:ed|t)?[- ]?out`, `burnout`, `exhaust(?:ed|ion)`, `drained`, `worn[- ]out`, `tired`, `fatigued?`,
		`apath(?:etic|y)`, `lethargic`, `listless`, `demotivat(?:ed|ion)`, `unmotivated`, `motivation`, `morale`,
		`(?:low|no|lacks?|lacking|lost) energy`, `low on energy`, `out of energy`, `lost (?:his|her|their) (?:spark|drive|edge)`,
		`mood`, `moody`, `mental(?:ly)?`, `depress(?:ed|ion)`, `gloomy`, `glum`, `on edge`, `edgy`, `irritab(?:le|ility)`, `touchy`, `sensitive`,
		`anxious`, `nervous`, `stress(?:ed|ful)?`, `angry`, `upset`, `frustrat(?:ed|ion)`, `struggl(?:e|es|ed|ing)`, `overwhelm(?:ed)?`,
		`checked out`, `disengaged`, `not engaged`, `not (?:him|her|them)sel(?:f|ves)`,
	)

	// 해명·외부 요인(externalCauseTerms 짝): 팀원이 일이 늦거나 어긋난 까닭으로 든 말(said 근거에만).
	externalCauseEN = enTerms(
		`because`, `due to`, `owing to`, `on account of`, `as a result of`, `the reason`, `reason (?:was|is|being)`, `that'?s why`, `which is why`,
		`(?:got|was|were|been|get|gets|getting) (?:pulled|dragged|roped|sucked) in(?:to)?`, `pulled (?:in|into|onto|off)`,
		`(?:urgent|emergency|incident|bug|issue|request|escalation)s? (?:came|come|comes|coming) (?:up|in)`,
		`urgent(?:ly)?`, `emergenc(?:y|ies)`, `incidents?`, `outages?`, `on[- ]call`, `firefight(?:ing)?`, `hot ?fix(?:es)?`, `escalations?`,
		`another team`, `other teams?`, `a different team`, `another project`, `other projects?`,
		`(?:deadline|priority|priorities|scope|requirements?|plan|schedule|spec|roadmap)s? (?:changed|moved|shifted|slipped|got (?:changed|moved|pushed)|was (?:changed|moved|pushed))`,
		`(?:was|were|got) (?:reassigned|asked to|told to|interrupted)`, `blocked (?:by|on)`, `waiting (?:on|for)`,
		`personal (?:reasons|matters|circumstances)`, `family (?:matters|reasons|emergency)`, `circumstances`,
	)
)

// hasFollowTrait reports "responsible" or "smart" used as a personality word
// (not "responsible for …", "smart pointer").
func hasFollowTrait(s string) bool {
	for _, m := range enTraitFollow.FindAllStringSubmatch(s, -1) {
		word := strings.ToLower(m[1])
		if strings.HasPrefix(word, "smart") {
			word = "smart"
		}
		if !enFollowAllowed[word][strings.ToLower(m[2])] {
			return true
		}
	}
	return false
}

func hasEmotionEN(s string) bool {
	return emotionEN.MatchString(s) || emotionGuessEN.MatchString(s) || feelSubjectEN.MatchString(s)
}

func hasTraitEN(s string) bool { return traitEN.MatchString(s) || hasFollowTrait(s) }
