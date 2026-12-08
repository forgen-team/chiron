package extract

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// 해명 맥락 보존. 기록에 팀원의 해명·사정이 함께 적힌 행동을 주의할 점으로 올릴 때
// 사정을 떼어 내면 기록이 팀원에게 더 불리해진다. isExplanation(said + 외부 요인 낱말)만으로는
// 다음이 빠져나갔다 — 해명 문장 자체가 주의할 점("다른 사람 시간을 뺏고 싶지 않았다고 말함"),
// 팀장이 승인·지시한 일("팀장 승인 후 넘겼다"), 직접 본 행동(did)에서 떼어 낸 사정.
//
// 그래서 주의할 점마다 기록 문장을 본다.
//   - 인용이 해명 문장 안에 있으면 버린다(해명은 성향 근거가 아니다).
//   - 기록의 해명이 팀장의 승인·지시를 말하면 버린다(팀장이 시킨 일은 팀원의 주의할 점이 아니다).
//   - 그 밖의 해명은 '상황'에 "본인 설명: “…”"으로 붙여 남긴다(사람이 승인할 때 사정을 함께 본다).
// 직접 본 행동(G1) 주의할 점의 인용이 횟수·때 없는 습관 일반화("계속 미룬다", "PR 을 늦게 올린다")면
// 관찰이 아니라 팀장의 해석으로 표시한다(user_interpretation).
// [추정] 낱말 표지 목록이다. 검토에서 모은 실제 문장 표본으로 맞췄다.

var (
	// 팀원이 한 말을 전하는 표지(한국어). "본인은 …", "… 라고 했다/설명했다/해명했다", "본인 말로는".
	reportedKO = regexp.MustCompile(`본인(?:은|이|도)?\s|본인 말로는|(?:다|라|자|까)고\s?(?:했|말했|말함|설명했|설명함|해명했|해명함|답했|한다|함)|해명`)
	// 까닭·동기 표지(한국어).
	reasonKO = []string{"때문", "라서", "어서", "아서", "해서", "이라", "려던", "려고", "싶지 않", "싶었", "먼저라", "승인", "끼어들", "바뀌", "밖이라", "중이라", "던 중", "긴급", "급한", "해명"}
	// 팀장의 승인·지시(한국어).
	directedKO = regexp.MustCompile(`팀장(?:님)?(?:이|께서|의)?\s?(?:승인|허락|지시|요청)|승인\s?(?:을\s?)?(?:받|후|하에|아래)|지시(?:로|에 따라|를 받)|팀장(?:님)?(?:이|께서)\s?[^.。\n]{0,30}(?:말해서|말씀해서|하라고|라고 해서|라고 했|먼저라)`)

	// 팀원이 한 말을 전하는 표지(영어). "according to ⟦P3⟧" 는 토큰 뒤에 \b 가 없어 "according to" 만 본다.
	reportedEN = enTerms(`explained`, `explains`, `said`, `says`, `told (?:me|us|the team|the lead|their lead)`, `mentioned`, `let (?:me|us) know`,
		`according to`, `in (?:their|his|her) words`, `(?:wrote|replied|answered) (?:that|back)`, `pointed out`, `clarified`)
	reasonEN = enTerms(`wanted to`, `want(?:ed)? to avoid`, `did ?n[o']t want`, `didn't want`, `so that`, `to avoid`, `in order to`,
		`out of (?:our|my|their|the) scope`, `outside (?:our|my|their|the) scope`, `not (?:our|my|their) (?:job|work|scope)`,
		`priorit(?:y|ies)`, `approv(?:ed|al)`, `in the middle of`, `was checking`, `were checking`,
		`(?:was|were|had been) (?:down|broken|out|unavailable|offline)`, `could ?n[o']t`, `couldn't`, `had ?n[o']t (?:sent|delivered|arrived|answered)`, `hadn't`,
		`(?:was|were) (?:already )?covering`, `(?:had been|has been|was|were|got) (?:moved|rescheduled|cancell?ed|delayed)`)
	directedEN = enTerms(`approv(?:ed|al)`, `sign(?:ed)?[- ]off`, `with (?:my|the lead'?s|the manager'?s) (?:ok|okay|go-ahead)`,
		`(?:i|the lead|the manager|their lead|their manager) (?:asked|told|said|instructed) (?:them|him|her|⟦[A-Z]+[0-9]*⟧)? ?to`,
		`as i asked`, `at my request`, `per my request`, `(?:i|the lead) said .{0,40} (?:first|comes first|came first)`,
		`(?:the )?plan (?:i|the lead|the manager) (?:shared|made|set|gave)`, `i (?:shared|set|gave|made) .{0,40} first`,
		`follow(?:ed|ing)? (?:my|the lead'?s|the manager'?s|that|the) (?:order|plan|priorit(?:y|ies)|instructions?)`)

	// 습관 일반화 표지 — 횟수·때 없이 늘 그렇다는 말.
	habitKO = []string{"계속", "늘 ", "항상", "맨날", "매번", "자주", "언제나", "툭하면", "번번이"}
	habitEN = enTerms(`always`, `never`, `constantly`, `keeps`, `keep (?:on )?\w+ing`, `all the time`, `every time`, `habitually`, `tends? to`, `usually`)
	// 때·횟수 표지 — 있으면 관찰로 본다.
	concreteMark = regexp.MustCompile(`[0-9０-９]|한\s?번|두\s?번|세\s?번|이틀|사흘|이번|지난|어제|오늘|월요일|화요일|수요일|목요일|금요일|주말|(?i:\b(?:once|twice|times?|yesterday|today|last|this (?:week|sprint|month)|monday|tuesday|wednesday|thursday|friday)\b)`)
)

// stressAxis is the built-in 부담 신호 axis, where the member's own words about load are the evidence.
const stressAxis = "stress_signs"

// MaxExplanationRunes bounds the explanation sentence copied into situation.
const MaxExplanationRunes = 120

type noteSentence struct {
	start, end int
	line       int // 줄(문단) 번호 — 해명은 같은 줄에서만 찾는다
	text       string
}

// splitSentences cuts a note at line breaks and sentence ends, keeping byte offsets.
func splitSentences(note string) []noteSentence {
	var out []noteSentence
	start, line := 0, 0
	flush := func(end int) {
		if t := strings.TrimSpace(note[start:end]); t != "" {
			out = append(out, noteSentence{start: start, end: end, line: line, text: t})
		}
		start = end
	}
	for i, r := range note {
		switch r {
		case '\n':
			flush(i + 1)
			line++
		case '.', '!', '?', '。':
			next := i + utf8.RuneLen(r)
			if next >= len(note) || note[next] == ' ' || note[next] == '\n' {
				flush(next)
			}
		}
	}
	flush(len(note))
	return out
}

// isExplanationSentence reports a sentence that passes on the member's own
// reason or motive for something ("본인은 장애 대응이 2번 끼어들었다고 설명했다").
func isExplanationSentence(s string) bool {
	if strings.Contains(s, "해명") {
		return true
	}
	if reportedKO.MatchString(s) && containsAny(s, reasonKO) {
		return true
	}
	// 팀장이 시킨·승인한 일이라고 전한 말도 해명이다("the plan I shared put feature work first").
	if (reportedKO.MatchString(s) || reportedEN.MatchString(s)) && isDirected(s) {
		return true
	}
	return reportedEN.MatchString(s) && (reasonEN.MatchString(s) || externalCauseEN.MatchString(s))
}

func isDirected(s string) bool {
	return directedKO.MatchString(s) || directedEN.MatchString(s)
}

// isGeneralization reports a quote that states a habit without a time or count
// ("문서 작업을 계속 미룬다", "PR 을 늦게 올린다").
func isGeneralization(quote string) bool {
	if concreteMark.MatchString(quote) {
		return false
	}
	return containsAny(quote, habitKO) || habitEN.MatchString(quote) || koreanPresentEnding(quote)
}

// koreanPresentEnding: the quote ends in the plain present ("미룬다", "올린다",
// "못한다", "않는다") — a 팀장's general statement, not a dated observation.
func koreanPresentEnding(s string) bool {
	s = strings.TrimRight(strings.TrimSpace(s), ".。!?'\"”’ ")
	if !strings.HasSuffix(s, "다") {
		return false
	}
	body := []rune(strings.TrimSuffix(s, "다"))
	if len(body) == 0 {
		return false
	}
	prev := body[len(body)-1]
	if prev == '는' {
		return true
	}
	// 받침 ㄴ(종성 4)으로 끝나는 음절 + 다: "룬다", "린다", "한다"
	if prev >= 0xAC00 && prev <= 0xD7A3 {
		return (prev-0xAC00)%28 == 4
	}
	return false
}

// explanationContext applies the E6 rules to one caution candidate. It returns
// a rejection reason, or "" after adding context to c (situation, interpretation).
func (v *validator) explanationContext(c *Candidate) Reason {
	sents := splitSentences(v.in.Note)
	own := -1
	for i, s := range sents {
		if c.QuoteStart >= s.start && c.QuoteStart < s.end {
			own = i
			break
		}
	}
	exp := ""
	if own >= 0 && isExplanationSentence(sents[own].text) {
		// 부담 신호 축의 본인 말("야근이 잦아서 힘들다고 했다")은 해명이 아니라 그 축의 근거다.
		if c.AxisKey != stressAxis && !quoteOutsideReport(c.Quote, sents[own].text) {
			return ReasonExplanationNotCaution
		}
		exp = sents[own].text
	} else {
		exp = nearestExplanation(sents, own)
	}
	if exp != "" {
		if isDirected(exp) {
			return ReasonDirectedNotCaution
		}
		c.Situation = withExplanation(c.Situation, exp)
		c.SituationNew = true
		c.Explained = true
		c.adjust("situation", ReasonExplanationContext)
	}
	c.cautionStatement(exp)
	if c.Grade == GradeG1 && !c.UserInterpretation && isGeneralization(c.Quote) {
		c.UserInterpretation = true
		c.adjust("user_interpretation", ReasonGeneralization)
	}
	return ""
}

// cautionStatement keeps a caution hypothesis sentence from reading as a habit
// or an intent: without a count or a time it is dropped (the 팀장 writes one),
// and when the note carries the member's explanation the sentence carries it too
// ("…공유를 미룬다" 대신 사정과 횟수가 함께 — E6 실측 #11·#15).
func (c *Candidate) cautionStatement(exp string) {
	if c.ProposedStatement == "" {
		return
	}
	if !concreteMark.MatchString(c.ProposedStatement) {
		c.ProposedStatement = ""
		c.adjust("proposed_statement", ReasonStatementNoCount)
		return
	}
	if exp != "" && !strings.Contains(c.ProposedStatement, exp) {
		c.ProposedStatement = withExplanation(c.ProposedStatement, exp)
		c.adjust("proposed_statement", ReasonStatementExplanation)
	}
}

// quoteOutsideReport: in a sentence like "회의 중 노트북으로 다른 작업을 2번 했고, 본인은 긴급 알림을
// 확인하던 중이라고 했다" the quote may be only the observed part — keep it then.
func quoteOutsideReport(quote, sentence string) bool {
	return !isExplanationSentence(quote) && !strings.Contains(quote, "본인") && !reportedEN.MatchString(quote) &&
		len(quote) < len(sentence)/2
}

// nearestExplanation returns an explanation from the same line as the quote:
// one of the next two sentences, else the one before, or "". A reason on
// another line is about something else in the note.
func nearestExplanation(sents []noteSentence, own int) string {
	if own < 0 {
		return ""
	}
	for _, i := range []int{own + 1, own + 2, own - 1} {
		if i >= 0 && i < len(sents) && sents[i].line == sents[own].line && isExplanationSentence(sents[i].text) {
			return sents[i].text
		}
	}
	return ""
}

// sensitiveContext: health·family·religion·union words. Such an explanation is
// not copied into situation (지시 5) — only that there is one.
var (
	sensitiveKO = []string{"수술", "병원", "진단", "치료", "입원", "통원", "약을", "임신", "출산", "육아", "장례", "이혼", "가족", "부모님", "아버지", "어머니", "아이가", "종교", "교회", "성당", "노조", "건강"}
	sensitiveEN = enTerms(`surgery`, `hospital\w*`, `doctors?`, `diagnos\w+`, `therapy`, `therapist`, `medication`, `pregnan\w+`, `maternity`, `paternity`,
		`funeral`, `divorce\w*`, `family`, `parents?`, `father`, `mother`, `kids?`, `child(?:ren)?`, `church`, `religio\w+`, `union`, `health`, `sick`, `illness`,
		`medical`, `dentist`, `clinic`)
)

func isSensitiveContext(s string) bool {
	return containsAny(s, sensitiveKO) || sensitiveEN.MatchString(s)
}

// withExplanation appends the explanation to situation, labelled in the
// note's language (the quote and the note are in the same language).
func withExplanation(situation, exp string) string {
	if strings.Contains(situation, exp) {
		return situation
	}
	if r := []rune(exp); len(r) > MaxExplanationRunes {
		exp = string(r[:MaxExplanationRunes]) + "…"
	}
	ko := hasHangul(exp)
	var label string
	switch {
	case isSensitiveContext(exp) && ko:
		label = "본인 설명 있음(민감 내용이라 기록에서 확인)"
	case isSensitiveContext(exp):
		label = "They gave an explanation (sensitive — see the record)"
	case ko:
		label = "본인 설명: “" + exp + "”"
	default:
		label = "Their explanation: “" + exp + "”"
	}
	if situation == "" {
		return label
	}
	return situation + " · " + label
}
