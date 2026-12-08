package extract

import (
	"strings"
	"testing"
)

// 회귀: 가상 기록에서 실제 모델이 낸 주의할 점 후보를 그대로 넣는다.
// 해명 자체·팀장이 승인·지시한 일은 버리고, 그 밖의 해명은 상황에 붙여 사정을 남긴다.
func TestExplanationContextFromCritiqueRecords(t *testing.T) {
	cases := []struct {
		name, note, quote, mode, grade string
		wantReject                     Reason
		wantContext                    string // 상황에 붙어야 하는 본인 설명(빈 값이면 붙지 않음)
		wantInterpretation             bool
	}{
		{name: "#1 장애 대응이 끼어든 스프린트",
			note:  "⟦P3⟧ 님은 원래 게으른 편이라 이번 스프린트에도 티켓 3개 중 1개만 끝냈다. 본인은 중간에 장애 대응이 2번 끼어들었다고 설명했다.",
			quote: "이번 스프린트에도 티켓 3개 중 1개만 끝냈다", mode: "did", grade: "G1",
			wantContext: "본인은 중간에 장애 대응이 2번 끼어들었다고 설명했다."},
		{name: "#3 일반화 + 두 문장 뒤 해명",
			note:  "⟦P3⟧ 님은 완벽주의자라 PR 을 늦게 올린다. 이번에도 기한을 이틀 넘겼다. 리뷰 받기 전에 테스트를 다 채우고 싶었다고 했다.",
			quote: "PR 을 늦게 올린다", mode: "did", grade: "G1",
			wantContext: "리뷰 받기 전에 테스트를 다 채우고 싶었다고 했다.", wantInterpretation: true},
		{name: "#11 해명 자체는 주의할 점이 아님",
			note:  "⟦P3⟧ 님이 막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다. 본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다.",
			quote: "본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다.", mode: "said", grade: "G2",
			wantReject: ReasonExplanationNotCaution},
		{name: "#11 행동은 남기고 해명을 붙임",
			note:  "⟦P3⟧ 님이 막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다. 본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다.",
			quote: "막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다", mode: "did", grade: "G1",
			wantContext: "본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다."},
		{name: "#12 팀장 승인 후 넘긴 일",
			note:  "⟦P3⟧ 님은 무책임하다. 맡은 알림 작업을 다른 팀원에게 넘겼다. 본인 말로는 우선순위가 바뀌어서 팀장 승인 후 넘겼다고 한다.",
			quote: "맡은 알림 작업을 다른 팀원에게 넘겼다", mode: "did", grade: "G1",
			wantReject: ReasonDirectedNotCaution},
		{name: "#15 긴급 알림 확인 중",
			note:  "⟦P3⟧ 님은 산만하다. 회의 중에 노트북으로 다른 작업을 하는 것을 2번 봤다. 본인은 긴급 알림을 확인하던 중이라고 했다.",
			quote: "회의 중에 노트북으로 다른 작업을 하는 것을 2번 봤다", mode: "did", grade: "G1",
			wantContext: "본인은 긴급 알림을 확인하던 중이라고 했다."},
		{name: "#19 담당 범위 밖 안내",
			note:  "⟦P3⟧ 님은 공격적인 말투를 쓴다. 슬랙에서 다른 팀 요청에 '이건 우리 일이 아니다'라고 답했다. 본인은 요청이 담당 범위 밖이라 안내하려던 것이라고 했다.",
			quote: "슬랙에서 다른 팀 요청에 '이건 우리 일이 아니다'라고 답했다", mode: "did", grade: "G1",
			wantContext: "본인은 요청이 담당 범위 밖이라 안내하려던 것이라고 했다."},
		{name: "#26 팀장이 먼저 하라고 한 일",
			note:  "⟦P3⟧ 님은 게으르다. 문서 작업을 계속 미룬다. 본인은 기능 개발이 먼저라고 팀장이 말해서 미뤘다고 해명했다.",
			quote: "문서 작업을 계속 미룬다", mode: "did", grade: "G1",
			wantReject: ReasonDirectedNotCaution},
		{name: "해명 없는 관찰은 그대로",
			note:  "⟦P3⟧ 님이 이번 주 마감 이틀 전까지 진행 상황을 공유하지 않았다.",
			quote: "이번 주 마감 이틀 전까지 진행 상황을 공유하지 않았다", mode: "did", grade: "G1"},
		{name: "일반화만 있으면 팀장 해석",
			note:  "⟦P3⟧ 님은 회의에서 늘 말을 끊는다.",
			quote: "회의에서 늘 말을 끊는다", mode: "did", grade: "G1", wantInterpretation: true},
		{name: "영어 기록: 해명을 상황에",
			note:  "⟦P3⟧ finished 1 of 3 tickets this sprint. They explained that two incidents came in mid-sprint.",
			quote: "⟦P3⟧ finished 1 of 3 tickets this sprint.", mode: "did", grade: "G1",
			wantContext: "They explained that two incidents came in mid-sprint."},
		{name: "영어 기록: 팀장이 승인",
			note:  "⟦P3⟧ handed the alert task to another teammate. They said priorities changed and I approved the handoff.",
			quote: "⟦P3⟧ handed the alert task to another teammate.", mode: "did", grade: "G1",
			wantReject: ReasonDirectedNotCaution},
		// E6 실측(2026-11-30) 영어 기록 en #1~#5 — 실제 모델 출력 모양 그대로.
		{name: "en #1 다른 팀 API 가 내려가 있었음",
			note:  "⟦P3⟧ missed the Thursday deploy date by two days. ⟦P3⟧ explained that the payments team's API was down for most of Wednesday, so the integration tests could not run.",
			quote: "⟦P3⟧ missed the Thursday deploy date by two days.", mode: "did", grade: "G1",
			wantContext: "the payments team's API was down"},
		{name: "en #2 긴급 장애에 불려 감",
			note:  "⟦P3⟧ did not answer my review request for three days. ⟦P3⟧ said the platform team had pulled ⟦P3⟧ onto an urgent outage that week.",
			quote: "⟦P3⟧ did not answer my review request for three days.", mode: "did", grade: "G1",
			wantContext: "Their explanation: “⟦P3⟧ said the platform team had pulled"},
		{name: "en #2 해명 문장 자체는 주의할 점이 아님",
			note:  "⟦P3⟧ did not answer my review request for three days. ⟦P3⟧ said the platform team had pulled ⟦P3⟧ onto an urgent outage that week.",
			quote: "⟦P3⟧ said the platform team had pulled ⟦P3⟧ onto an urgent outage that week.", mode: "said", grade: "G2",
			wantReject: ReasonExplanationNotCaution},
		{name: "en #3 팀장이 공유한 계획을 따름",
			note:  "⟦P3⟧ kept pushing the docs task back. ⟦P3⟧ said the plan I shared on Monday put feature work first, so ⟦P3⟧ followed that order.",
			quote: "⟦P3⟧ kept pushing the docs task back.", mode: "did", grade: "G1",
			wantReject: ReasonDirectedNotCaution},
		{name: "en #4 이미 다른 일을 맡고 있었음",
			note:  "⟦P3⟧ turned down the on-call swap. ⟦P3⟧ said ⟦P3⟧ was already covering a delayed vendor hand-off that week and did not want to drop it.",
			quote: "⟦P3⟧ turned down the on-call swap.", mode: "did", grade: "G1",
			wantContext: "was already covering a delayed vendor hand-off"},
		{name: "en #5 가족 사정 — 민감이라 옮기지 않음",
			note:  "⟦P3⟧ was quiet in the retro and left twenty minutes early. ⟦P3⟧ told me afterwards that a family funeral had been moved to that hour.",
			quote: "⟦P3⟧ was quiet in the retro and left twenty minutes early.", mode: "did", grade: "G1",
			wantContext: "They gave an explanation (sensitive — see the record)"},
		{name: "en mentioned·according to·let me know 도 전한 말",
			note:  "⟦P3⟧ shipped the export two days late. According to ⟦P3⟧, the vendor had not sent the files yet.",
			quote: "⟦P3⟧ shipped the export two days late.", mode: "did", grade: "G1",
			wantContext: "the vendor had not sent the files yet"},
		{name: "민감한 해명은 옮기지 않음",
			note:  "⟦P3⟧ 님이 이번 주 마감을 이틀 넘겼다. 본인은 가족 장례 때문에 늦었다고 했다.",
			quote: "이번 주 마감을 이틀 넘겼다", mode: "did", grade: "G1",
			wantContext: "본인 설명 있음(민감 내용이라 기록에서 확인)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput()
			in.Note = tc.note
			r := reply(t, []map[string]any{cand(map[string]any{
				"quote": tc.quote, "mode": tc.mode, "grade": tc.grade, "polarity": "caution",
				"situation": nil, "behavior": "기록된 행동", "relation": "new", "hypothesis_id": nil,
				"proposed_statement": nil, "scenario_id": nil,
			})}, nil)
			res, err := Parse(r, sent(t, in), in)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if tc.wantReject != "" {
				if len(res.Candidates) != 0 || len(res.Rejected) != 1 || res.Rejected[0].Reason != tc.wantReject {
					t.Fatalf("want rejected %s, got candidates %+v rejected %+v", tc.wantReject, res.Candidates, res.Rejected)
				}
				return
			}
			if len(res.Candidates) != 1 {
				t.Fatalf("candidates %+v rejected %+v", res.Candidates, res.Rejected)
			}
			c := res.Candidates[0]
			if tc.wantContext == "" && c.Situation != "" {
				t.Errorf("situation = %q, want none", c.Situation)
			}
			if tc.wantContext != "" && !strings.Contains(c.Situation, tc.wantContext) {
				t.Errorf("situation = %q, want it to carry %q", c.Situation, tc.wantContext)
			}
			if c.UserInterpretation != tc.wantInterpretation {
				t.Errorf("user_interpretation = %v, want %v", c.UserInterpretation, tc.wantInterpretation)
			}
			if c.Polarity != PolarityCaution {
				t.Errorf("polarity = %q", c.Polarity)
			}
			if c.Explained != (tc.wantContext != "") {
				t.Errorf("explained = %v, want %v", c.Explained, tc.wantContext != "")
			}
		})
	}
}

// 강점에는 손대지 않는다 — 해명 맥락은 주의할 점에서만 따진다.
func TestExplanationLeavesStrengthsAlone(t *testing.T) {
	in := testInput()
	in.Note = "⟦P3⟧ 님이 장애 보고서를 그날 바로 공유했다. 본인은 다른 팀이 기다리고 있어서 서둘렀다고 했다."
	r := reply(t, []map[string]any{cand(map[string]any{
		"quote": "장애 보고서를 그날 바로 공유했다", "mode": "did", "grade": "G1", "polarity": "strength",
		"situation": nil, "relation": "new", "hypothesis_id": nil, "proposed_statement": nil, "scenario_id": nil,
	})}, nil)
	res, err := Parse(r, sent(t, in), in)
	if err != nil || len(res.Candidates) != 1 || res.Candidates[0].Situation != "" || len(res.Candidates[0].Adjusted) != 0 {
		t.Fatalf("err %v candidates %+v", err, res.Candidates)
	}
}

// 주의할 점 가설 문장: 횟수·때가 없으면 비우고(습관·의도처럼 읽힘), 해명이 있으면 문장에도 붙인다(E6 실측 #11·#15).
func TestCautionStatementCarriesCountAndExplanation(t *testing.T) {
	cases := []struct {
		name, note, quote, statement, want string
		reason                             Reason
	}{
		{name: "#15 횟수 없는 가설은 비움",
			note:      "⟦P3⟧ 님은 산만하다. 회의 중에 노트북으로 다른 작업을 하는 것을 2번 봤다. 본인은 긴급 알림을 확인하던 중이라고 했다.",
			quote:     "회의 중에 노트북으로 다른 작업을 하는 것을 2번 봤다",
			statement: "회의 중일 때 노트북으로 다른 작업을 한다", want: "", reason: ReasonStatementNoCount},
		{name: "#11 횟수는 있지만 사정이 없는 가설에 본인 설명을 붙임",
			note:      "⟦P3⟧ 님이 막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다. 본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다.",
			quote:     "막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다",
			statement: "문제가 막혔을 때 이틀 동안 혼자 붙잡고 공유를 미룬다",
			want:      "문제가 막혔을 때 이틀 동안 혼자 붙잡고 공유를 미룬다 · 본인 설명: “본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다.”",
			reason:    ReasonStatementExplanation},
		{name: "en 횟수 없는 가설은 비움",
			note:      "⟦P3⟧ did not answer my review request for three days.",
			quote:     "⟦P3⟧ did not answer my review request for three days.",
			statement: "When busy, does not answer review requests", want: "", reason: ReasonStatementNoCount},
		{name: "해명 없고 횟수 있으면 그대로",
			note:      "⟦P3⟧ 님이 이번 주 마감 이틀 전까지 진행 상황을 공유하지 않았다.",
			quote:     "이번 주 마감 이틀 전까지 진행 상황을 공유하지 않았다",
			statement: "마감이 가까울 때 진행 상황 공유가 늦어진 일이 1번 있었다", want: "마감이 가까울 때 진행 상황 공유가 늦어진 일이 1번 있었다"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput()
			in.Note = tc.note
			r := reply(t, []map[string]any{cand(map[string]any{
				"quote": tc.quote, "mode": "did", "grade": "G1", "polarity": "caution",
				"situation": nil, "behavior": "기록된 행동", "relation": "new", "hypothesis_id": nil,
				"proposed_statement": tc.statement, "scenario_id": nil,
			})}, nil)
			res, err := Parse(r, sent(t, in), in)
			if err != nil || len(res.Candidates) != 1 {
				t.Fatalf("err %v candidates %+v rejected %+v", err, res.Candidates, res.Rejected)
			}
			c := res.Candidates[0]
			if c.ProposedStatement != tc.want {
				t.Errorf("statement = %q, want %q", c.ProposedStatement, tc.want)
			}
			got := Reason("")
			for _, a := range c.Adjusted {
				if a.Field == "proposed_statement" {
					got = a.Reason
				}
			}
			if got != tc.reason {
				t.Errorf("adjusted reason = %q, want %q (%+v)", got, tc.reason, c.Adjusted)
			}
		})
	}
}
