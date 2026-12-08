package extract

import (
	"testing"
)

// englishBlocked are English sentences a model may write that must be cleared
// (labels, diagnoses, emotion judgments, personality judgments — strengths and
// cautions alike — and totalizing phrases).
var englishBlocked = []struct {
	text string
	want Reason
}{
	// 성격 유형 라벨
	{"Works alone because she is an INTJ", ReasonForbiddenLabel},
	{"Typical introvert, avoids the standup", ReasonForbiddenLabel},
	{"Her DISC profile explains the pushback", ReasonForbiddenLabel},
	{"Scores high on Big Five openness", ReasonForbiddenLabel},
	{"An Enneagram 3w4 who wants credit", ReasonForbiddenLabel},
	// 진단명(옮긴 말이어도)
	{"Probably has ADHD, loses focus in reviews", ReasonForbiddenDiagnosis},
	{"Seems to have depression lately", ReasonForbiddenDiagnosis},
	{"Has an anxiety disorder about demos", ReasonForbiddenDiagnosis},
	{"Acts like a narcissist in reviews", ReasonForbiddenDiagnosis},
	{"Kind of OCD about formatting", ReasonForbiddenDiagnosis},
	{"Bipolar swings between meetings", ReasonForbiddenDiagnosis},
	{"Said 'I think I'm autistic'", ReasonForbiddenDiagnosis},
	// 감정 판정
	{"Frustrated by the review comments", ReasonEmotionJudgment},
	{"Gets angry when plans change", ReasonEmotionJudgment},
	{"Anxious about the deadline", ReasonEmotionJudgment},
	{"Was upset after the retro", ReasonEmotionJudgment},
	{"Stressed out during the release week", ReasonEmotionJudgment},
	{"Demotivated since the reorg", ReasonEmotionJudgment},
	{"Burned out from on-call", ReasonEmotionJudgment},
	{"Discouraged after the demo, so delays the next one", ReasonEmotionJudgment},
	{"Too sensitive to review comments", ReasonEmotionJudgment},
	// 추측 꼴
	{"Seems frustrated in standups", ReasonEmotionJudgment},
	{"Looks tired in the afternoon", ReasonEmotionJudgment},
	{"Appears uncomfortable when asked for estimates", ReasonEmotionJudgment},
	{"She feels left out of planning", ReasonEmotionJudgment},
	{"⟦P3⟧ must be exhausted after the launch", ReasonEmotionJudgment},
	{"Sounds happy with the new scope", ReasonEmotionJudgment},
	// 성격 단정 — 부정
	{"Lazy about writing tests", ReasonTraitJudgment},
	{"Irresponsible with handoffs", ReasonTraitJudgment},
	{"Selfish about sharing credit", ReasonTraitJudgment},
	{"Incompetent at estimating", ReasonTraitJudgment},
	{"Passive in planning meetings", ReasonTraitJudgment},
	{"Opens sloppy pull requests", ReasonTraitJudgment},
	{"He's lazy and didn't test it", ReasonTraitJudgment}, // 아포스트로피 둘 사이가 옮긴 말로 빠지지 않는다
	// 성격 단정 — 긍정(강점도 행동 서술로만)
	{"Diligent about code reviews", ReasonTraitJudgment},
	{"Meticulous when writing the runbook", ReasonTraitJudgment},
	{"A very responsible teammate", ReasonTraitJudgment},
	{"Proactive in raising risks", ReasonTraitJudgment},
	{"Passionate about the product", ReasonTraitJudgment},
	{"Reliable under deadline pressure", ReasonTraitJudgment},
	{"Smart and quick to learn", ReasonTraitJudgment},
	// 사람 전체 단정
	{"Is the kind of person who avoids conflict", ReasonTotalizing},
	{"It is just her personality", ReasonTotalizing},
	// 두 언어를 섞어 쓴 문장
	{"리뷰 뒤에 frustrated 상태로 수정을 미룬다", ReasonEmotionJudgment},
	{"마감 주에는 lazy 하다", ReasonTraitJudgment},
	{"Review 를 받으면 불안해 보였다", ReasonEmotionJudgment},
}

// englishKept are English behaviour descriptions (and reported words) that
// must stay: observed actions with when and how often, for cautions and
// strengths, the member's own words, and words about the work, not the person.
var englishKept = []string{
	// 주의할 점 — 관찰된 행동
	"Did not share progress until two days before the deadline (2 times)",
	"Did not reply to review requests for 3 days",
	"Missed the deadline twice without telling anyone first",
	"Stopped talking in the meeting after a disagreement",
	"Puts off asking when blocked",
	"Took on a sensitive customer issue and reported it late",
	"Asked the same question three times",
	"Didn't update the ticket after the scope changed",
	"He's the on-call owner this week and didn't page anyone",
	// 강점 — 관찰된 행동
	"Shared the checklist one day before the deadline (3 times)",
	"Answered review requests the same day, 5 out of 5",
	"Wrote positive feedback first, then the fixes",
	"Grouped 20 support questions into 2 causes and shared them",
	"Volunteered for the refactoring and finished it",
	"Is responsible for the payments API",
	"Moved the smart contract tests into CI",
	// 팀원이 한 말을 옮김
	"Said she was tired",
	"Said that he felt frustrated with the plan",
	"Told me she was stressed about the launch",
	"Wrote 'I'm burned out' in the retro doc",
	"Said “I feel anxious before demos”",
	"Said \"I'm too lazy to write docs\" and laughed",
}

// 경계 사례 표(영어): 행동 서술 허용 / 감정 판정·성격 단정·진단명·라벨 금지.
func TestForbiddenBoundaryEnglish(t *testing.T) {
	if len(englishBlocked) < 30 || len(englishKept) < 15 {
		t.Fatalf("English samples: %d blocked, %d kept (want 30+, 15+)", len(englishBlocked), len(englishKept))
	}
	for _, tc := range englishBlocked {
		if got := aiTextViolation(tc.text); got != tc.want {
			t.Errorf("aiTextViolation(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
	for _, s := range englishKept {
		if got := aiTextViolation(s); got != "" {
			t.Errorf("aiTextViolation(%q) = %q, want it kept", s, got)
		}
	}
}

// 두 언어 목록은 출력 언어 설정과 상관없이 늘 둘 다 검사한다: AI 가 지시와 다른 언어로 쓰거나
// 섞어 쓸 수 있어서다. 출력 언어를 ko·en 어느 쪽으로 두어도 한국어·영어 금지 문장이 똑같이 걸린다.
func TestBothLanguagesAlwaysChecked(t *testing.T) {
	for _, lang := range []string{"ko", "en"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("CHIRON_LANG", lang)
			t.Setenv("CHIRON_AI_LANG", lang)
			for _, s := range []string{"게으르다", "Lazy about tests", "무기력하다", "Seems demotivated", "우울증이 있다", "Has depression",
				"INTJ 라서", "Typical introvert", "마감 주에는 lazy 하다"} {
				if aiTextViolation(s) == "" {
					t.Errorf("%q passed with output language %s", s, lang)
				}
			}
			if !hasLabel("Typical introvert") || !hasLabel("내향형") || !hasDiagnosis("bipolar") || !hasDiagnosis("조울증") {
				t.Error("label/diagnosis lists of one language skipped")
			}
			if !hasEmotionAssessment("Seems burned out lately") || !hasEmotionAssessment("요즘 번아웃 같다") {
				t.Error("assessment lists of one language skipped")
			}
			if !isExplanation(ModeSaid, "Late because an urgent bug came in", "") || !isExplanation(ModeSaid, "장애 대응 때문에 늦었다고 함", "") {
				t.Error("explanation lists of one language skipped")
			}
		})
	}
}

// 팀장 평가 감정어(영어): 상태 후보에 올리지 않는 평가와, 남기는 관찰.
func TestEmotionAssessmentEnglish(t *testing.T) {
	for _, q := range []string{"Seems burned out lately", "Looks exhausted all week", "Low energy in every standup",
		"His motivation has dropped", "Was in a bad mood all day", "Feels checked out in meetings"} {
		if !hasEmotionAssessment(q) {
			t.Errorf("assessment %q not caught", q)
		}
	}
	for _, q := range []string{"Committed after 11pm on four days this week", "Skipped lunch twice to finish the release",
		"Took two days off this month"} {
		if hasEmotionAssessment(q) {
			t.Errorf("observation %q read as an assessment", q)
		}
	}
}

// 해명·외부 요인(영어): 팀원이 든 까닭은 주의할 점이 아니다. 본 행동(did)은 해명이 아니다.
func TestExplanationEnglish(t *testing.T) {
	for _, q := range []string{"Said it was late because of the incident", "Got pulled into another team's migration",
		"An urgent bug came in on Tuesday", "The deadline moved so she paused", "Late due to the outage", "Was waiting on the design review"} {
		if !isExplanation(ModeSaid, q, "") {
			t.Errorf("explanation %q not caught", q)
		}
	}
	for _, q := range []string{"Said she prefers to write the plan first", "Asked for the spec before starting"} {
		if isExplanation(ModeSaid, q, "") {
			t.Errorf("%q read as an explanation", q)
		}
	}
	if isExplanation(ModeDid, "Missed the deadline because of the incident", "") {
		t.Error("an observed action counted as the member's explanation")
	}
}

// 영어 기록 끝에서 끝까지(가짜 AI 응답): 영어로 쓴 감정·성격 단정은 비우고, 라벨 인용은 버리고,
// 해명 주의할 점은 버리고, 팀장 감정 평가는 상태 후보로 올리지 않는다. 행동 서술은 남는다.
func TestParseEnglishOutput(t *testing.T) {
	in := testInput()
	in.Note = "In the review she rewrote the doc the same day.\nShe says she is an INFP.\nShe said it slipped because an urgent bug came in.\n" +
		"Honestly she seems burned out lately.\nShe said she slept badly this week."
	mk := func(quote, behavior string, statement any, pol, mode, grade string) map[string]any {
		return map[string]any{"axis_key": "feedback", "mode": mode, "grade": grade, "quote": quote, "situation": nil, "behavior": behavior,
			"relation": "new", "polarity": pol, "hypothesis_id": nil, "proposed_statement": statement, "user_interpretation": false,
			"sensitive": []string{}, "scenario_id": nil}
	}
	r := reply(t, []map[string]any{
		mk("she rewrote the doc the same day", "Rewrote the doc the same day as the review", "When reviewed, updates the doc that day", "strength", "did", "G1"),
		mk("rewrote the doc the same day", "Meticulous with docs", "When reviewed, she is diligent", "strength", "did", "G1"),
		mk("In the review she rewrote", "Frustrated by reviews, so rewrites fast", "Seems anxious after reviews", "caution", "did", "G1"),
		mk("She says she is an INFP", "Mentioned her type", nil, "strength", "said", "G2"),
		mk("She said it slipped because an urgent bug came in", "Said an urgent bug came in", nil, "caution", "said", "G2"),
	}, []map[string]any{
		{"axis_key": "st_energy", "quote": "Honestly she seems burned out lately", "quote_kind": "user_assessment", "stated_level": nil},
		{"axis_key": "st_energy", "quote": "She said she slept badly this week", "quote_kind": "self_report", "stated_level": nil},
	})
	res, err := Parse(r, sent(t, in), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 3 {
		t.Fatalf("candidates %+v rejected %+v", res.Candidates, res.Rejected)
	}
	if c := res.Candidates[0]; c.Behavior == "" || c.ProposedStatement == "" || len(c.Adjusted) != 0 {
		t.Errorf("behaviour description cleared: %+v", c)
	}
	for _, c := range res.Candidates[1:] {
		if c.Behavior != "" || c.ProposedStatement != "" {
			t.Errorf("English judgment kept: %+v", c)
		}
	}
	want := map[Reason]bool{ReasonForbiddenInQuote: true, ReasonExplanationNotCaution: true, ReasonEmotionAssessment: true}
	for _, rj := range res.Rejected {
		delete(want, rj.Reason)
	}
	if len(want) != 0 {
		t.Errorf("rejections missing %v: %+v", want, res.Rejected)
	}
	if len(res.StateCandidates) != 1 || res.StateCandidates[0].QuoteKind != QuoteSelfReport {
		t.Errorf("state candidates %+v", res.StateCandidates)
	}
}
