package persona

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

var selNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

// testAxes are the six trait axes of the 001 seed, all unknown.
func testAxes() []AxisState {
	return []AxisState{
		{Key: "intake", Label: "일 받는 방식", Sort: 10, Importance: 1, Level: Unknown},
		{Key: "blocked", Label: "막혔을 때 행동", Sort: 20, Importance: 1, Level: Unknown},
		{Key: "feedback", Label: "피드백 수용", Sort: 30, Importance: 1, Level: Unknown},
		{Key: "motivation_drivers", Label: "동기 요인", Sort: 40, Importance: 1, Level: Unknown, Sensitive: true},
		{Key: "stress_signs", Label: "스트레스 드러남", Sort: 50, Importance: 1, Level: Unknown, Sensitive: true},
		{Key: "channel", Label: "소통 채널", Sort: 60, Importance: 1, Level: Unknown},
	}
}

// testBank is 6 axes × 4 kinds × 3 items ("intake-A1"), like the 002 seed.
func testBank() []Scenario {
	out := []Scenario{}
	for _, a := range testAxes() {
		for _, k := range []ScenarioKind{KindPref, KindPast, KindSituation, KindObserve} {
			for i := 1; i <= 3; i++ {
				out = append(out, Scenario{ID: fmt.Sprintf("%s-%s%d", a.Key, string(k[0]), i), AxisKey: a.Key, Kind: k})
			}
		}
	}
	return out
}

func baseInput() SelectInput {
	return SelectInput{Axes: testAxes(), Bank: testBank(), QuestionSlots: MaxQuestions, ObservationSlots: MaxObservations, Now: selNow}
}

func withAxis(in SelectInput, key string, change func(*AxisState)) SelectInput {
	axes := append([]AxisState(nil), in.Axes...)
	for i := range axes {
		if axes[i].Key == key {
			change(&axes[i])
		}
	}
	in.Axes = axes
	return in
}

func ids(picks []Pick) []string {
	out := []string{}
	for _, p := range picks {
		out = append(out, p.ScenarioID)
	}
	return out
}

func axesOf(picks []Pick) []string {
	out := []string{}
	for _, p := range picks {
		out = append(out, p.AxisKey)
	}
	return out
}

// checkInvariants: 3단계 — ≤3 questions, no D among questions, one per
// axis, ≤1 sensitive, not three of one kind, ≤2 observations (all D), reasons set.
func checkInvariants(t *testing.T, in SelectInput, sel Selection) {
	t.Helper()
	sensitive := sensitiveSet(in.Axes)
	seen := map[string]bool{}
	nSensitive := 0
	kinds := map[ScenarioKind]int{}
	all := append(append([]Pick(nil), in.Fixed...), sel.Questions...)
	for _, p := range all {
		if p.Kind == KindObserve {
			continue
		}
		if seen[p.AxisKey] {
			t.Errorf("axis %s asked twice: %v", p.AxisKey, ids(all))
		}
		seen[p.AxisKey] = true
		if sensitive[p.AxisKey] {
			nSensitive++
		}
		kinds[p.Kind]++
	}
	if len(sel.Questions) > in.QuestionSlots || nSensitive > MaxSensitive {
		t.Errorf("questions %v: %d sensitive", ids(sel.Questions), nSensitive)
	}
	if len(all) == 3 && len(kinds) == 1 {
		t.Errorf("three questions of one kind: %v", ids(all))
	}
	for _, p := range sel.Questions {
		if p.Kind == KindObserve || p.Reason == "" {
			t.Errorf("bad question %+v", p)
		}
	}
	if len(sel.Observations) > in.ObservationSlots {
		t.Errorf("observations %v", ids(sel.Observations))
	}
	for _, p := range sel.Observations {
		if p.Kind != KindObserve || p.Reason == "" {
			t.Errorf("bad observation %+v", p)
		}
	}
}

func TestSelectScenariosTable(t *testing.T) {
	daysAgo := func(n int) time.Time { return selNow.AddDate(0, 0, -n) }
	cases := []struct {
		name      string
		in        SelectInput
		questions []string
		obs       []string
		confirm   bool
	}{
		{
			// 첫 면담: A(선호)부터, 셋 다 A 가 되지 않게 셋째는 B, 민감 축 없음(P 동률 → 축 순서).
			name: "new member", in: baseInput(),
			questions: []string{"intake-A1", "blocked-A1", "feedback-B1"},
			obs:       []string{"channel-D1", "intake-D1"},
		},
		{
			name: "sensitive axes capped at one",
			in: withAxis(withAxis(baseInput(), "stress_signs", func(a *AxisState) { a.Importance = 3 }),
				"motivation_drivers", func(a *AxisState) { a.Importance = 2 }),
			questions: []string{"stress_signs-A1", "intake-A1", "blocked-B1"},
			obs:       []string{"feedback-D1", "channel-D1"},
		},
		{
			name: "fixed sensitive question blocks another sensitive one",
			in: func() SelectInput {
				in := withAxis(baseInput(), "stress_signs", func(a *AxisState) { a.Importance = 3 })
				in.Fixed = []Pick{{ScenarioID: "motivation_drivers-B2", AxisKey: "motivation_drivers", Kind: KindPast}}
				in.QuestionSlots = 2
				return in
			}(),
			questions: []string{"intake-A1", "blocked-A1"},
			obs:       []string{"feedback-D1", "channel-D1"},
		},
		{
			// F(a)=0.3: 직전 면담에서 intake 질문을 답하기 싫어함 → 뒤로 밀리고 그 항목은 180일 제외.
			name: "declined in last meeting",
			in: func() SelectInput {
				in := baseInput()
				in.History = []PastMeeting{{HeldAt: daysAgo(14), Items: []PastItem{{ScenarioID: "intake-A1", AxisKey: "intake", Outcome: OutcomeDeclined}}}}
				return in
			}(),
			// 셋째는 민감 축 1개 허용 안에서 다음 P 인 동기 요인 — A 셋이 되지 않게 C(민감 축 첫 질문 A 또는 C).
			questions: []string{"blocked-A1", "feedback-A1", "motivation_drivers-C1"},
			obs:       []string{"channel-D1", "intake-D1"},
		},
		{
			// 거부 쿨다운 180일·물음 90일: 100일 전에 거부한 A1 은 아직 빠지고, 100일 전에 물은 A2 는 다시 쓸 수 있다.
			name: "declined cooldown outlasts asked cooldown",
			in: func() SelectInput {
				in := baseInput()
				in.History = []PastMeeting{
					{HeldAt: daysAgo(30), Items: []PastItem{{ScenarioID: "channel-A1", AxisKey: "channel", Outcome: OutcomeAsked}}},
					{HeldAt: daysAgo(100), Items: []PastItem{
						{ScenarioID: "intake-A1", AxisKey: "intake", Outcome: OutcomeDeclined},
						{ScenarioID: "blocked-A1", AxisKey: "blocked", Outcome: OutcomeAsked},
						{ScenarioID: "feedback-A1", AxisKey: "feedback", Outcome: OutcomeNotAsked},
					}},
				}
				return in
			}(),
			questions: []string{"intake-A2", "blocked-A1", "feedback-B1"},
			obs:       []string{"channel-D1", "intake-D1"},
		},
		{
			// F(a)=0.6: 직전 2회 연속 intake 를 물었음 → 다른 축이 먼저.
			name: "asked in the last two meetings",
			in: func() SelectInput {
				in := baseInput()
				item := func(id string) []PastItem {
					return []PastItem{{ScenarioID: id, AxisKey: "intake", Outcome: OutcomeAsked}}
				}
				in.History = []PastMeeting{{HeldAt: daysAgo(14), Items: item("intake-A1")}, {HeldAt: daysAgo(28), Items: item("intake-A2")}}
				return in
			}(),
			// 셋째는 민감 축 1개 허용 안에서 다음 P 인 동기 요인 — A 셋이 되지 않게 C(민감 축 첫 질문 A 또는 C).
			questions: []string{"blocked-A1", "feedback-A1", "motivation_drivers-C1"},
			obs:       []string{"channel-D1", "intake-D1"},
		},
		{
			// 신호 목적: 지연 연속 → blocked·intake ×1.5. 다른 축이 더 불확실해도 먼저 온다.
			name: "delay_streak signal weights blocked and intake",
			in: func() SelectInput {
				in := baseInput()
				for _, k := range []string{"intake", "blocked"} {
					in = withAxis(in, k, func(a *AxisState) { a.Level = Low; a.SaidN, a.DidN = 1, 1; a.NewestAt = daysAgo(10) })
				}
				in.Purpose = Purpose{Signal: PurposeDelayStreak}
				return in
			}(),
			// U: unknown 1.0 vs low 0.7·1.5 = 1.05 → blocked·intake 먼저(동률이면 축 순서).
			questions: []string{"intake-B1", "blocked-B1", "feedback-A1"},
			// 낮음(말·행동 둘 다)은 B 다음 D 라 관찰 과제도 그 두 축.
			obs: []string{"intake-D1", "blocked-D1"},
		},
		{
			name: "stress_new signal weights the sensitive axes, still one",
			in: func() SelectInput {
				in := baseInput()
				in.Purpose = Purpose{Signal: PurposeStressNew}
				return in
			}(),
			questions: []string{"motivation_drivers-A1", "intake-A1", "blocked-B1"},
			obs:       []string{"feedback-D1", "channel-D1"},
		},
		{
			// 2단계 표: 충돌 → B, 낮음·말만 → D 1순위(질문은 B), 관찰 과제는 '말 근거만' 축 먼저.
			name: "conflict and said-only axes",
			in: func() SelectInput {
				in := withAxis(baseInput(), "blocked", func(a *AxisState) { a.Level = Conflict; a.SaidN, a.DidN = 1, 2; a.NewestAt = daysAgo(5) })
				return withAxis(in, "feedback", func(a *AxisState) { a.Level = Low; a.SaidN = 2; a.NewestAt = daysAgo(5) })
			}(),
			// P: feedback 0.7+0.2 = 0.9 = blocked 충돌 0.9 < 모름 1.0 → 질문은 모름 축, 관찰 과제가 두 축을 맡는다.
			questions: []string{"intake-A1", "motivation_drivers-A1", "channel-B1"},
			obs:       []string{"feedback-D1", "blocked-D1"},
		},
		{
			name: "medium without condition asks a C situation",
			in: func() SelectInput {
				in := baseInput()
				for _, k := range []string{"intake", "blocked", "feedback", "channel"} {
					in = withAxis(in, k, func(a *AxisState) { a.Level = Medium; a.SaidN, a.DidN = 2, 1; a.NewestAt = daysAgo(3) })
				}
				in.QuestionSlots = 3
				return in
			}(),
			questions: []string{"motivation_drivers-A1", "intake-C1", "blocked-C1"},
			obs:       []string{"intake-D1", "blocked-D1"},
		},
		{
			name: "settled axes offer one thing to confirm",
			in: func() SelectInput {
				in := baseInput()
				for i, a := range in.Axes {
					in = withAxis(in, a.Key, func(x *AxisState) { x.Level = High; x.SaidN, x.DidN = 2, 2; x.NewestAt = daysAgo(10 + i) })
				}
				return in
			}(),
			questions: []string{"channel-B1"}, obs: []string{}, confirm: true,
		},
		{
			name: "replace one slot keeps the others fixed",
			in: func() SelectInput {
				in := baseInput()
				in.Fixed = []Pick{{ScenarioID: "blocked-A1", AxisKey: "blocked", Kind: KindPref}, {ScenarioID: "feedback-B1", AxisKey: "feedback", Kind: KindPast}}
				in.Exclude = []string{"intake-A1"}
				in.QuestionSlots, in.ObservationSlots = 1, 0
				return in
			}(),
			questions: []string{"intake-A2"}, obs: []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sel := SelectScenarios(tc.in)
			checkInvariants(t, tc.in, sel)
			if got := strings.Join(ids(sel.Questions), ","); got != strings.Join(tc.questions, ",") {
				t.Errorf("questions %s, want %s", got, strings.Join(tc.questions, ","))
			}
			if got := strings.Join(ids(sel.Observations), ","); got != strings.Join(tc.obs, ",") {
				t.Errorf("observations %s, want %s", got, strings.Join(tc.obs, ","))
			}
			if sel.Confirm != tc.confirm {
				t.Errorf("confirm %v", sel.Confirm)
			}
		})
	}
}

// 단계 2 검증: 새 팀원 첫 준비는 A/B 위주 3개·민감 축 ≤1, 근거를 넣으면 다음 준비가 바뀐다.
func TestFirstPrepAndEvidenceChangesNextPrep(t *testing.T) {
	first := SelectScenarios(baseInput())
	if len(first.Questions) != 3 {
		t.Fatalf("first prep %v", ids(first.Questions))
	}
	for _, q := range first.Questions {
		if q.Kind != KindPref && q.Kind != KindPast {
			t.Errorf("first prep has %s", q.Kind)
		}
	}
	// intake 에 말 근거 2건(서로 다른 날) → 낮음·말만: 질문은 B, 관찰 과제가 intake 로.
	next := baseInput()
	next = withAxis(next, "intake", func(a *AxisState) { a.Level = Low; a.SaidN = 2; a.NewestAt = selNow.AddDate(0, 0, -1) })
	next.History = []PastMeeting{{HeldAt: selNow.AddDate(0, 0, -1), Items: []PastItem{
		{ScenarioID: "intake-A1", AxisKey: "intake", Outcome: OutcomeAsked},
		{ScenarioID: "blocked-A1", AxisKey: "blocked", Outcome: OutcomeAsked},
		{ScenarioID: "feedback-B1", AxisKey: "feedback", Outcome: OutcomeAsked},
	}}}
	second := SelectScenarios(next)
	checkInvariants(t, next, second)
	if strings.Join(ids(first.Questions), ",") == strings.Join(ids(second.Questions), ",") {
		t.Fatalf("next prep did not change: %v", ids(second.Questions))
	}
	if ids(second.Observations)[0] != "intake-D1" {
		t.Errorf("said-only axis should get the first observation: %v", ids(second.Observations))
	}
	for _, q := range second.Questions {
		if q.ScenarioID == "intake-A1" || q.ScenarioID == "blocked-A1" || q.ScenarioID == "feedback-B1" {
			t.Errorf("asked within 90 days but picked again: %s", q.ScenarioID)
		}
	}
}

func TestReasonsNameAxisLevelAndPurpose(t *testing.T) {
	in := withAxis(baseInput(), "blocked", func(a *AxisState) {
		a.Level = Conflict
		a.SaidN, a.DidN = 1, 2
		a.NewestAt = selNow.AddDate(0, 0, -130)
	})
	in.Purpose = Purpose{Signal: PurposeDelayStreak}
	sel := SelectScenarios(in)
	var got string
	for _, q := range sel.Questions {
		if q.AxisKey == "blocked" {
			got = q.Reason
		}
	}
	for _, want := range []string{"막혔을 때 행동 — 충돌(말 1 · 행동 2)", "과거 사례", "130일 전", "추정 대비 지연 연속"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason %q lacks %q", got, want)
		}
	}
	for _, q := range append(sel.Questions, sel.Observations...) {
		for _, banned := range []string{"점수", "순위", "0."} {
			if strings.Contains(q.Reason, banned) {
				t.Errorf("reason shows a score-like word %q: %q", banned, q.Reason)
			}
		}
	}
}

func TestSituationMatchAndKnownPurpose(t *testing.T) {
	in := baseInput()
	in.Bank = append([]Scenario(nil), in.Bank...)
	for i := range in.Bank {
		if in.Bank[i].ID == "intake-A3" {
			in.Bank[i].TargetsSituation = "마감 압박"
		}
	}
	in.Purpose = Purpose{Situation: " 마감 압박 ", RehearsalAxes: []string{"intake"}}
	sel := SelectScenarios(in)
	if sel.Questions[0].ScenarioID != "intake-A3" || !strings.Contains(sel.Questions[0].Reason, "연습할 상황") {
		t.Fatalf("situation match first: %+v", sel.Questions[0])
	}
	if !KnownPurpose("") || !KnownPurpose(PurposeStateDrop) || KnownPurpose("rank") {
		t.Fatal("KnownPurpose")
	}
}

func TestDiversityRelaxedOnlyWhenNothingElse(t *testing.T) {
	in := baseInput()
	// A 만 남은 은행: 다양성을 지킬 수 없으니 질문 수를 줄이지 않고 A 셋을 고른다.
	bank := []Scenario{}
	for _, s := range in.Bank {
		if s.Kind == KindPref {
			bank = append(bank, s)
		}
	}
	in.Bank = bank
	sel := SelectScenarios(in)
	if got := strings.Join(axesOf(sel.Questions), ","); got != "intake,blocked,feedback" {
		t.Fatalf("relaxed questions %s", got)
	}
}

// The reason line follows the server language; the English one names the
// same things and has no score-like or judging words.
func TestReasonsEnglish(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	in := withAxis(baseInput(), "blocked", func(a *AxisState) {
		a.Level = Conflict
		a.SaidN, a.DidN = 1, 2
		a.NewestAt = selNow.AddDate(0, 0, -130)
	})
	in.Purpose = Purpose{Signal: PurposeDelayStreak}
	sel := SelectScenarios(in)
	var got string
	for _, q := range sel.Questions {
		if q.AxisKey == "blocked" {
			got = q.Reason
		}
	}
	for _, want := range []string{"— conflicting (said 1 · did 2)", "past examples", "130 days old", "delays against the estimate in a row"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason %q lacks %q", got, want)
		}
	}
	for _, q := range append(sel.Questions, sel.Observations...) {
		if regexp.MustCompile(`(?i)\b(score|rank|ranking|average)\b|0\.`).MatchString(q.Reason) {
			t.Errorf("reason shows a score-like word: %q", q.Reason)
		}
	}
}
