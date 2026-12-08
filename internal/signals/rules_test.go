package signals

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// evalOne evaluates one member (id testMember, cadence 14 unless set).
func evalOne(t *testing.T, cfg Config, m MemberInput) Result {
	t.Helper()
	m.MemberID = testMember
	if m.MeetingCadenceDays == 0 {
		m.MeetingCadenceDays = 14
	}
	res, err := Evaluate(Input{Now: testNow, Members: []MemberInput{m}, Config: cfg})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	return res
}

func byRule(res Result, k RuleKey) []Signal {
	var out []Signal
	for _, s := range res.Signals {
		if s.Rule == k {
			out = append(out, s)
		}
	}
	return out
}

func preset(t *testing.T, p Preset) Config {
	t.Helper()
	c, err := ConfigFromPreset(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func meeting(id string, ageDays int, asked ...string) Meeting {
	return Meeting{ID: id, HeldAt: ago(ageDays), AskedAxes: asked}
}

// 검증: "급변 체크 2건으로 state_drop 이 뜨고 민감도 '둔감'에서는 안 뜸".
func TestStateDropFiresAndInsensitiveDoesNot(t *testing.T) {
	checks := func() []StateCheck {
		return []StateCheck{chk(t, "a", AxisStress, 2, 10), chk(t, "b", AxisStress, 4, 3)}
	}
	normal := byRule(evalOne(t, preset(t, PresetNormal), MemberInput{StateChecks: checks()}), RuleStateDrop)
	if len(normal) != 1 {
		t.Fatalf("보통: %d state_drop, want 1", len(normal))
	}
	s := normal[0]
	if !reflect.DeepEqual(s.Refs.CheckIDs, []string{"a", "b"}) || s.Refs.Axis != string(AxisStress) || !s.OccurredAt.Equal(ago(3)) {
		t.Errorf("signal = %+v", s)
	}
	if !strings.Contains(s.Basis[0], "스트레스 2 → 4") || !strings.Contains(strings.Join(s.Basis, "\n"), "근거 b") {
		t.Errorf("basis = %q", s.Basis)
	}
	if got := byRule(evalOne(t, preset(t, PresetInsensitive), MemberInput{StateChecks: checks()}), RuleStateDrop); len(got) != 0 {
		t.Fatalf("둔감: %d state_drop, want 0", len(got))
	}
}

type dropCase struct {
	name     string
	preset   Preset
	checks   func() []StateCheck
	meetings []Meeting
	want     int
}

// stateDropCases cover step size per preset and the bad direction per axis.
func stateDropCases(t *testing.T) []dropCase {
	return []dropCase{
		{"step 2 exactly", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 3, 10), chk(t, "b", AxisStress, 5, 3)}
		}, nil, 1},
		{"step 1 under 보통", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 3, 10), chk(t, "b", AxisStress, 4, 3)}
		}, nil, 0},
		{"step 1 under 민감", PresetSensitive, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 3, 10), chk(t, "b", AxisStress, 4, 3)}
		}, nil, 1},
		{"step 3 under 둔감", PresetInsensitive, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 1, 10), chk(t, "b", AxisStress, 4, 3)}
		}, nil, 1},
		{"good direction", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 5, 10), chk(t, "b", AxisStress, 2, 3)}
		}, nil, 0},
		{"motivation down is bad", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisMotivation, 4, 10), chk(t, "b", AxisMotivation, 2, 3)}
		}, nil, 1},
		{"motivation up is not", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisMotivation, 2, 10), chk(t, "b", AxisMotivation, 4, 3)}
		}, nil, 0},
	}
}

// stateDropGapCases cover gaps, recovery, meetings and excluded / overwritten checks.
func stateDropGapCases(t *testing.T) []dropCase {
	exB := rec("b", AxisStress, 5, 3)
	exB.Excluded = true
	fixB := rec("b2", AxisStress, 3, 3)
	fixB.SupersedesID, fixB.OverrideReason = "b", "다시 보니 보통"
	return []dropCase{
		{"gap 21 days", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 4, 24), chk(t, "b", AxisEnergy, 2, 3)}
		}, nil, 1},
		{"gap 22 days not bridged", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 4, 25), chk(t, "b", AxisEnergy, 2, 3)}
		}, nil, 0},
		{"no interpolation over 40 days", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 5, 43), chk(t, "b", AxisEnergy, 1, 3)}
		}, nil, 0},
		{"unknown between is skipped", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 2, 12), chk(t, "u", AxisStress, LevelUnknown, 8), chk(t, "b", AxisStress, 4, 3)}
		}, nil, 1},
		{"recovered later", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 2, 12), chk(t, "b", AxisStress, 4, 8), chk(t, "c", AxisStress, 2, 2)}
		}, nil, 0},
		{"same-day meeting keeps it", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 2, 10), chk(t, "b", AxisStress, 4, 3)}
		}, []Meeting{meeting("mt", 3)}, 1},
		{"later meeting ends it", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 2, 10), chk(t, "b", AxisStress, 4, 3)}
		}, []Meeting{meeting("mt", 2)}, 0},
		{"excluded check unused", PresetNormal, func() []StateCheck { return []StateCheck{chk(t, "a", AxisStress, 2, 10), mustCheck(t, exB)} }, nil, 0},
		{"overwritten original unused", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 2, 10), chk(t, "b", AxisStress, 5, 3), mustCheck(t, fixB)}
		}, nil, 0},
	}
}

func TestStateDropBoundaries(t *testing.T) {
	for _, tc := range append(stateDropCases(t), stateDropGapCases(t)...) {
		t.Run(tc.name, func(t *testing.T) {
			res := evalOne(t, preset(t, tc.preset), MemberInput{StateChecks: tc.checks(), Meetings: tc.meetings})
			if got := len(byRule(res, RuleStateDrop)); got != tc.want {
				t.Fatalf("state_drop = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestStateDropNearbyEvents(t *testing.T) {
	m := MemberInput{
		StateChecks:   []StateCheck{chk(t, "a", AxisStress, 2, 20), chk(t, "b", AxisStress, 4, 10)},
		Interruptions: []Interruption{{ID: "i-in", Kind: "incident", StartsOn: ago(5), Hours: 3}, {ID: "i-out", Kind: "oncall", StartsOn: ago(40)}},
		Interventions: []Intervention{{ID: "act", Summary: "리뷰 당번 빼기", StartedOn: ago(12)}},
		Work: []WorkItem{{ID: "w", Title: "결제 API", Status: WorkDone, FinishedAt: ago(15), ActualHours: 12,
			Forecast: &FixedForecast{P05Hours: 2, P95Hours: 8}}},
	}
	sigs := byRule(evalOne(t, DefaultConfig(), m), RuleStateDrop)
	if len(sigs) != 1 {
		t.Fatalf("state_drop = %d", len(sigs))
	}
	r := sigs[0].Refs
	if !reflect.DeepEqual(r.InterruptionIDs, []string{"i-in"}) || !reflect.DeepEqual(r.InterventionIDs, []string{"act"}) ||
		!reflect.DeepEqual(r.WorkItemIDs, []string{"w"}) {
		t.Fatalf("refs = %+v", r)
	}
	text := strings.Join(sigs[0].Basis, "\n")
	for _, banned := range []string{"때문", "효과", "개선", "악화"} {
		if strings.Contains(text, banned) {
			t.Errorf("basis has causal word %q: %s", banned, text)
		}
	}
}

func TestStateLowStreak(t *testing.T) {
	tests := []struct {
		name    string
		preset  Preset
		checks  func() []StateCheck
		want    int
		wantIDs []string
	}{
		{"two high stress", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 5, 3)}
		}, 1, []string{"a", "b"}},
		{"stress 3 is not bad", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 3, 3)}
		}, 0, nil},
		{"one bad under 보통", PresetNormal, func() []StateCheck { return []StateCheck{chk(t, "a", AxisStress, 4, 3)} }, 0, nil},
		{"one bad under 민감", PresetSensitive, func() []StateCheck { return []StateCheck{chk(t, "a", AxisStress, 4, 3)} }, 1, []string{"a"}},
		{"two bad under 둔감", PresetInsensitive, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 2, 10), chk(t, "b", AxisEnergy, 1, 3)}
		}, 0, nil},
		{"energy 2 is bad", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 2, 10), chk(t, "b", AxisEnergy, 1, 3)}
		}, 1, []string{"a", "b"}},
		{"latest 21 days ago used", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 30), chk(t, "b", AxisStress, 4, 21)}
		}, 1, []string{"a", "b"}},
		{"latest 22 days ago stale", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 30), chk(t, "b", AxisStress, 4, 22)}
		}, 0, nil},
		{"good check ends run", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 5, 6), chk(t, "c", AxisStress, 2, 2)}
		}, 0, nil},
		{"longer run keeps first n", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "ok", AxisStress, 2, 20), chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 5, 6), chk(t, "c", AxisStress, 4, 2)}
		}, 1, []string{"a", "b"}},
		{"unknown neither breaks nor counts", PresetNormal, func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "u", AxisStress, LevelUnknown, 6)}
		}, 0, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sigs := byRule(evalOne(t, preset(t, tc.preset), MemberInput{StateChecks: tc.checks()}), RuleStateLowStreak)
			if len(sigs) != tc.want {
				t.Fatalf("state_low_streak = %d, want %d", len(sigs), tc.want)
			}
			if tc.want == 1 && !reflect.DeepEqual(sigs[0].Refs.CheckIDs, tc.wantIDs) {
				t.Fatalf("check ids = %v, want %v", sigs[0].Refs.CheckIDs, tc.wantIDs)
			}
		})
	}
}

func TestStateLowStreakFingerprintStable(t *testing.T) {
	two := []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 5, 6)}
	three := append(append([]StateCheck{}, two...), chk(t, "c", AxisStress, 4, 2))
	f2 := byRule(evalOne(t, DefaultConfig(), MemberInput{StateChecks: two}), RuleStateLowStreak)
	f3 := byRule(evalOne(t, DefaultConfig(), MemberInput{StateChecks: three}), RuleStateLowStreak)
	if len(f2) != 1 || len(f3) != 1 || f2[0].Fingerprint != f3[0].Fingerprint {
		t.Fatalf("fingerprint changed as the run grew: %v vs %v", f2, f3)
	}
	if !strings.Contains(f3[0].Title, "3번 연속") {
		t.Errorf("title = %q", f3[0].Title)
	}
}

func TestStateLowStreakShowsOpenIntervention(t *testing.T) {
	m := MemberInput{
		StateChecks:   []StateCheck{chk(t, "a", AxisStress, 4, 10), chk(t, "b", AxisStress, 4, 3)},
		Interventions: []Intervention{{ID: "act", Summary: "리뷰 당번 빼기", StartedOn: ago(8)}, {ID: "done", Summary: "끝난 조치", StartedOn: ago(30), EndedOn: ago(20)}},
	}
	sigs := byRule(evalOne(t, DefaultConfig(), m), RuleStateLowStreak)
	if len(sigs) != 1 || !reflect.DeepEqual(sigs[0].Refs.InterventionIDs, []string{"act"}) {
		t.Fatalf("signals = %+v", sigs)
	}
	if !strings.Contains(strings.Join(sigs[0].Basis, "\n"), "조치 「리뷰 당번 빼기」 진행 중") {
		t.Errorf("basis = %q", sigs[0].Basis)
	}
}

func TestStateStale(t *testing.T) {
	open := []Intervention{{ID: "act", Summary: "일 줄이기", StartedOn: ago(40)}}
	ended := []Intervention{{ID: "act", Summary: "일 줄이기", StartedOn: ago(40), EndedOn: ago(1)}}
	tests := []struct {
		name   string
		checks func() []StateCheck
		acts   []Intervention
		want   int
	}{
		{"31 days with open action", func() []StateCheck { return []StateCheck{chk(t, "a", AxisEnergy, 3, 31)} }, open, 1},
		{"30 days", func() []StateCheck { return []StateCheck{chk(t, "a", AxisEnergy, 3, 30)} }, open, 0},
		{"unknown counts as a check", func() []StateCheck {
			return []StateCheck{chk(t, "a", AxisEnergy, 3, 40), chk(t, "u", AxisEnergy, LevelUnknown, 5)}
		}, open, 0},
		{"no open action", func() []StateCheck { return []StateCheck{chk(t, "a", AxisEnergy, 3, 31)} }, ended, 0},
		{"no checks, action 40 days", func() []StateCheck { return nil }, open, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sigs := byRule(evalOne(t, DefaultConfig(), MemberInput{StateChecks: tc.checks(), Interventions: tc.acts}), RuleStateStale)
			if len(sigs) != tc.want {
				t.Fatalf("state_stale = %d, want %d", len(sigs), tc.want)
			}
		})
	}
}

func fc(p95 float64) *FixedForecast {
	return &FixedForecast{P05Hours: 1, P95Hours: p95, P90Date: ago(-30)}
}

func done(id string, actual, p95 float64, finishedAgo int) WorkItem {
	return WorkItem{ID: id, Title: "일 " + id, Status: WorkDone, StartedAt: ago(finishedAgo + 5),
		FinishedAt: ago(finishedAgo), ActualHours: actual, Forecast: fc(p95)}
}

func TestDelayStreak(t *testing.T) {
	overdue := WorkItem{ID: "p", Title: "진행 중", Status: WorkInProgress, StartedAt: ago(20),
		Forecast: &FixedForecast{P05Hours: 1, P95Hours: 8, P90Date: ago(1)}}
	dueToday := overdue
	dueToday.Forecast = &FixedForecast{P95Hours: 8, P90Date: testNow}
	tests := []struct {
		name string
		work []WorkItem
		acks []Ack
		want int
	}{
		{"two over P95", []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 3)}, nil, 1},
		{"equal to P95 is inside", []WorkItem{done("a", 10, 8, 9), done("b", 8, 8, 3)}, nil, 0},
		{"latest inside breaks streak", []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 5), done("c", 4, 8, 1)}, nil, 0},
		{"only one finished", []WorkItem{done("a", 10, 8, 3)}, nil, 0},
		{"no forecast skipped", []WorkItem{done("a", 10, 8, 9), {ID: "x", Status: WorkDone, FinishedAt: ago(5), ActualHours: 1}, done("b", 9, 8, 3)}, nil, 1},
		{"in progress past 90% date", []WorkItem{overdue}, nil, 1},
		{"in progress due today", []WorkItem{dueToday}, nil, 0},
		{"acked after", []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 3)}, []Ack{{Rule: RuleDelayStreak, At: ago(1)}}, 0},
		{"acked before", []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 3)}, []Ack{{Rule: RuleDelayStreak, At: ago(5)}}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sigs := byRule(evalOne(t, DefaultConfig(), MemberInput{Work: tc.work, Acks: tc.acks}), RuleDelayStreak)
			if len(sigs) != tc.want {
				t.Fatalf("delay_streak = %d, want %d", len(sigs), tc.want)
			}
		})
	}
}

func TestDelayStreakInterruptionsFirst(t *testing.T) {
	m := MemberInput{
		Work: []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 3)},
		Interruptions: []Interruption{
			{ID: "leave", Kind: "leave", StartsOn: ago(8), EndsOn: ago(7)},
			{ID: "inc", Kind: "incident", StartsOn: ago(6), Hours: 2.5},
			{ID: "old", Kind: "incident", StartsOn: ago(60), Hours: 4},
		},
	}
	sigs := byRule(evalOne(t, DefaultConfig(), m), RuleDelayStreak)
	if len(sigs) != 1 {
		t.Fatalf("delay_streak = %d", len(sigs))
	}
	s := sigs[0]
	if s.Basis[0] != "방해 요인 먼저 보세요." || !strings.Contains(s.Basis[1], "방해 요인 2건 (휴가 2일, 그 밖 2.5시간)") {
		t.Fatalf("basis = %q", s.Basis)
	}
	if !reflect.DeepEqual(s.Refs.WorkItemIDs, []string{"a", "b"}) || !reflect.DeepEqual(s.Refs.InterruptionIDs, []string{"leave", "inc"}) {
		t.Fatalf("refs = %+v", s.Refs)
	}
}

func TestNoMeeting(t *testing.T) {
	tests := []struct {
		name     string
		meetings []Meeting
		started  int // days ago, 0 = unset
		want     int
	}{
		{"21 days is 14×1.5", []Meeting{meeting("a", 21)}, 0, 0},
		{"22 days", []Meeting{meeting("old", 40), meeting("a", 22)}, 0, 1},
		{"latest meeting counts", []Meeting{meeting("old", 40), meeting("a", 5)}, 0, 0},
		{"never met, started 22 days ago", nil, 22, 1},
		{"never met, nothing to count from", nil, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := MemberInput{Meetings: tc.meetings}
			if tc.started > 0 {
				m.StartedWithAt = ago(tc.started)
			}
			sigs := byRule(evalOne(t, DefaultConfig(), m), RuleNoMeeting)
			if len(sigs) != tc.want {
				t.Fatalf("no_meeting = %d, want %d", len(sigs), tc.want)
			}
			if tc.want == 1 && len(tc.meetings) > 0 && !sigs[0].OccurredAt.Equal(addDays(ago(22), 22)) {
				t.Errorf("occurred at %v", sigs[0].OccurredAt)
			}
		})
	}
}

func conflict(id, axis string, sinceAgo int) ConflictSpan {
	return ConflictSpan{HypothesisID: id, AxisKey: axis, Statement: "가설 " + id, SayDo: true, Since: ago(sinceAgo),
		SupportQuote: "괜찮아요", ContradictQuote: "리뷰를 미룸"}
}

func TestConflictRise(t *testing.T) {
	resolved := conflict("r", "blocked", 50)
	resolved.Until = ago(20)
	tests := []struct {
		name      string
		conflicts []ConflictSpan
		meetings  []Meeting
		want      int
	}{
		{"two new in 30 days", []ConflictSpan{conflict("a", "intake", 10), conflict("b", "intake", 29)}, nil, 1},
		{"second is 30 days old", []ConflictSpan{conflict("a", "intake", 10), conflict("b", "intake", 30), conflict("c", "intake", 31)}, nil, 0},
		{"axes rose 1 → 2", []ConflictSpan{conflict("old", "intake", 60), conflict("a", "feedback", 5)}, nil, 1},
		{"axes same", []ConflictSpan{conflict("old", "intake", 60), resolved, conflict("a", "feedback", 5)}, nil, 0},
		{"asked axis in later meeting", []ConflictSpan{conflict("a", "intake", 10), conflict("b", "intake", 20)}, []Meeting{meeting("m", 3, "intake")}, 0},
		{"asked before conflict", []ConflictSpan{conflict("a", "intake", 10), conflict("b", "intake", 20)}, []Meeting{meeting("m", 25, "intake")}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sigs := byRule(evalOne(t, DefaultConfig(), MemberInput{Conflicts: tc.conflicts, Meetings: tc.meetings}), RuleConflictRise)
			if len(sigs) != tc.want {
				t.Fatalf("conflict_rise = %d, want %d", len(sigs), tc.want)
			}
			if tc.want == 1 && !strings.Contains(strings.Join(sigs[0].Basis, "\n"), "말-행동 충돌") {
				t.Errorf("basis = %q", sigs[0].Basis)
			}
		})
	}
}

func ev(id, grade string, approvedAgo int) Evidence {
	return Evidence{ID: id, AxisKey: AxisStressSigns, Grade: grade, Quote: "회의에서 말수가 줄어듦",
		Behavior: "말수가 줄어든다", ObservedAt: ago(approvedAgo + 1), ApprovedAt: ago(approvedAgo)}
}

func TestStressNew(t *testing.T) {
	excluded := ev("x", GradeObserved, 2)
	excluded.Excluded = true
	other := ev("o", GradeObserved, 2)
	other.AxisKey = "blocked"
	tests := []struct {
		name     string
		preset   Preset
		evidence []Evidence
		meetings []Meeting
		acks     []Ack
		want     int
	}{
		{"G1 13 days ago", PresetNormal, []Evidence{ev("a", "G1", 13)}, nil, nil, 1},
		{"G1 14 days ago", PresetNormal, []Evidence{ev("a", "G1", 14)}, nil, nil, 0},
		{"G2 is not behavior", PresetNormal, []Evidence{ev("a", "G2", 2)}, nil, nil, 0},
		{"excluded", PresetNormal, []Evidence{excluded}, nil, nil, 0},
		{"other axis", PresetNormal, []Evidence{other}, nil, nil, 0},
		{"둔감 needs 2", PresetInsensitive, []Evidence{ev("a", "G1", 2)}, nil, nil, 0},
		{"둔감 with 2", PresetInsensitive, []Evidence{ev("a", "G1", 2), ev("b", "G1", 5)}, nil, nil, 1},
		{"meeting later day ends", PresetNormal, []Evidence{ev("a", "G1", 3)}, []Meeting{meeting("m", 1)}, nil, 0},
		{"meeting same day keeps", PresetNormal, []Evidence{ev("a", "G1", 3)}, []Meeting{meeting("m", 3)}, nil, 1},
		{"확인함", PresetNormal, []Evidence{ev("a", "G1", 3)}, nil, []Ack{{Rule: RuleStressNew, At: ago(1)}}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := MemberInput{Evidence: tc.evidence, Meetings: tc.meetings, Acks: tc.acks}
			if got := len(byRule(evalOne(t, preset(t, tc.preset), m), RuleStressNew)); got != tc.want {
				t.Fatalf("stress_new = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestStressNewOwnSign(t *testing.T) {
	m := MemberInput{
		Evidence: []Evidence{ev("a", "G1", 2)},
		OwnSigns: []OwnSign{{HypothesisID: "h", Statement: "바쁠 때 말수가 줄어든다", Behavior: " 말수가 줄어든다 "}},
	}
	sigs := byRule(evalOne(t, DefaultConfig(), m), RuleStressNew)
	if len(sigs) != 1 || !strings.Contains(strings.Join(sigs[0].Basis, "\n"), "본인이 말한 신호와 비슷해요") ||
		!reflect.DeepEqual(sigs[0].Refs.HypothesisIDs, []string{"h"}) {
		t.Fatalf("signals = %+v", sigs)
	}
}

// 팀원별 덮어쓰기: one member's override changes only that member.
func TestMemberOverride(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Members = map[string]map[RuleKey]Override{
		"calm": {RuleStateDrop: {Rule: Rule{Enabled: true, Params: Params{Step: 3, MaxGapDays: 21}}, Reason: "원래 기복이 큼, 본인 말"}},
		"off":  {RuleStateDrop: {Rule: Rule{Enabled: false}, Reason: "이 규칙 끄기"}},
	}
	mk := func(id string) MemberInput {
		a := rec(id+"-a", AxisStress, 2, 10)
		b := rec(id+"-b", AxisStress, 4, 3)
		a.MemberID, b.MemberID = id, id
		return MemberInput{MemberID: id, MeetingCadenceDays: 14, StateChecks: []StateCheck{mustCheck(t, a), mustCheck(t, b)}}
	}
	res, err := Evaluate(Input{Now: testNow, Config: cfg, Members: []MemberInput{mk("calm"), mk("plain"), mk("off")}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range byRule(res, RuleStateDrop) {
		got = append(got, s.MemberID)
	}
	if !reflect.DeepEqual(got, []string{"plain"}) {
		t.Fatalf("state_drop members = %v, want [plain]", got)
	}
}

func TestEvaluateInputErrors(t *testing.T) {
	other := chk(t, "c", AxisStress, 3, 1)
	other.MemberID = "someone-else"
	tests := []struct {
		name string
		in   Input
	}{
		{"zero now", Input{Config: DefaultConfig()}},
		{"no member id", Input{Now: testNow, Members: []MemberInput{{MeetingCadenceDays: 14}}}},
		{"zero cadence", Input{Now: testNow, Members: []MemberInput{{MemberID: "m"}}}},
		{"check of another member", Input{Now: testNow, Members: []MemberInput{{MemberID: testMember, MeetingCadenceDays: 14, StateChecks: []StateCheck{other}}}}},
		{"bad config", Input{Now: testNow, Config: Config{Base: map[RuleKey]Rule{RuleStateStale: {Enabled: true}}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Evaluate(tc.in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
		})
	}
}

// Output order is member input order, then the table order — never a
// ranking — and the same input gives the same fingerprints.
func TestOrderAndDeterminism(t *testing.T) {
	m := MemberInput{
		Meetings:    []Meeting{meeting("a", 40)},
		Work:        []WorkItem{done("a", 10, 8, 9), done("b", 9, 8, 3)},
		StateChecks: []StateCheck{chk(t, "s1", AxisStress, 3, 30), chk(t, "s2", AxisStress, 3, 25)},
	}
	first := evalOne(t, DefaultConfig(), m)
	second := evalOne(t, DefaultConfig(), m)
	var rules []RuleKey
	for _, s := range first.Signals {
		rules = append(rules, s.Rule)
	}
	if want := []RuleKey{RuleDelayStreak, RuleNoMeeting}; !reflect.DeepEqual(rules, want) {
		t.Fatalf("rules = %v, want %v", rules, want)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("same input gave different output")
	}
}

// The state axis names follow the server language.
func TestStateAxisLabelLanguage(t *testing.T) {
	for lang, want := range map[string][]string{"ko": {"스트레스", "동기", "에너지", "몰입"}, "en": {"Stress", "Motivation", "Energy", "Engagement"}} {
		t.Setenv(i18n.EnvLang, lang)
		for i, a := range StateAxes {
			if got := a.Label(); got != want[i] {
				t.Errorf("CHIRON_LANG=%s: %s label %q, want %q", lang, a, got, want[i])
			}
		}
	}
	if StateAxis("nope").Label() != "" {
		t.Error("unknown axis must have no label")
	}
}
