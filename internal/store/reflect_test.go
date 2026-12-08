package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// 돌아보기 시험 자료: 면담·근거·가설·준비한 면담을 사람마다 다르게 둔다.
func seedReflect(t *testing.T, st *SQLiteStore) (jieun, garam, narae Member) {
	t.Helper()
	ctx := context.Background()
	jieun = newMember(t, st, "지은", 100) // 면담 없음, 함께 일한 지 100일 → 21일 넘음
	garam = newMember(t, st, "가람", 100)
	narae = newMember(t, st, "나래", 100)
	exec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES
		('g1', ?, ?, 'recorded', ?, ?), ('n1', ?, ?, 'recorded', ?, ?)`,
		garam.ID, day(5), day(5), day(5), narae.ID, day(30), day(30), day(30))
	// 준비한 면담: 어제(기록 안 함) · 내일(다가오는 면담)
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES
		('p1', ?, ?, 'planned', ?, ?), ('p2', ?, ?, 'planned', ?, ?)`,
		garam.ID, testNow.AddDate(0, 0, -1).Format("2006-01-02"), day(2), day(2),
		narae.ID, testNow.AddDate(0, 0, 1).Format("2006-01-02"), day(2), day(2))

	add := func(m Member, axis, polarity string, daysAgo int, hyp *NewHypothesis) Evidence {
		ev, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: axis, SourceKind: "manual", ObservedAt: day(daysAgo),
			Mode: "did", Grade: "G1", Quote: "관찰", Polarity: polarity, NewHypothesis: hyp, NewHypothesisStance: "support"})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	// 지은 blocked: 강점만 4개(치우침). 첫 근거가 가설을 세운다(120일 전 → 오래된 가설).
	add(jieun, "blocked", PolarityStrength, 120, &NewHypothesis{Statement: "막히면 먼저 묻는다"})
	for i := 0; i < 3; i++ {
		add(jieun, "blocked", PolarityStrength, 200+i, nil)
	}
	// 지은 intake: 주의할 점만 2개(판단 보류). 10일 전 근거가 세운 가설은 오래되지 않았다.
	add(jieun, "intake", PolarityCaution, 10, &NewHypothesis{Statement: "범위가 열리면 미룬다", Polarity: PolarityCaution})
	add(jieun, "intake", PolarityCaution, 12, nil)
	// 가람 blocked: 강점 2 · 주의 2 → 치우치지 않음. 제외한 근거는 세지 않는다.
	add(garam, "blocked", PolarityStrength, 3, nil)
	add(garam, "blocked", PolarityStrength, 4, nil)
	add(garam, "blocked", PolarityCaution, 5, nil)
	add(garam, "blocked", PolarityCaution, 6, nil)
	// 365일 넘은 근거는 세지 않는다 — 나래 feedback 은 강점 5개지만 모두 400일 전이라 없음.
	for i := 0; i < 5; i++ {
		add(narae, "feedback", PolarityStrength, 400+i, nil)
	}
	// 나래: 뒷받침 근거 없는 내 판단 가설(만든 지 100일).
	h, err := st.AddHypothesis(ctx, narae.ID, "channel", NewHypothesis{Statement: "글로 받는 걸 편해한다", Origin: OriginJudgment})
	if err != nil {
		t.Fatal(err)
	}
	exec(t, st, `UPDATE hypotheses SET created_at = ? WHERE id = ?`, day(100), h.ID)
	return jieun, garam, narae
}

func TestReflectFourLists(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	jieun, garam, narae := seedReflect(t, st)
	v, err := st.Reflect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// ① 면담을 오래 못 한 사람: 마지막 면담(없으면 함께 시작한 날)이 오래된 순 — 지은(100일) · 나래(30일). 가람(5일)은 없다.
	if len(v.Meetings) != 2 || v.Meetings[0].MemberID != jieun.ID || v.Meetings[1].MemberID != narae.ID {
		t.Fatalf("meetings %+v", v.Meetings)
	}
	if v.Meetings[0].LastMeetingAt != nil || v.Meetings[0].Days != 100 || v.Meetings[1].LastMeetingAt == nil || v.Meetings[1].Days != 30 {
		t.Fatalf("meeting facts %+v %+v", v.Meetings[0], v.Meetings[1])
	}
	if v.Meetings[1].CadenceDays != 14 || v.Meetings[1].Factor != 1.5 {
		t.Fatalf("meeting rule %+v", v.Meetings[1])
	}
	// ② 치우친 근거: 지은 blocked 강점 4. 판단 보류: 지은 intake 주의 2.
	if len(v.Polarity) != 1 || v.Polarity[0].MemberID != jieun.ID || v.Polarity[0].AxisKey != "blocked" || v.Polarity[0].Strength != 4 || v.Polarity[0].Caution != 0 {
		t.Fatalf("polarity %+v", v.Polarity)
	}
	if len(v.PolarityHeld) != 1 || v.PolarityHeld[0].AxisKey != "intake" || v.PolarityHeld[0].Caution != 2 {
		t.Fatalf("held %+v", v.PolarityHeld)
	}
	// ③ 다시 볼 가설: 지은 blocked(마지막 뒷받침 120일 전)가 나래 내 판단(뒷받침 없음, 만든 지 100일)보다 먼저.
	if len(v.Hypotheses) != 2 || v.Hypotheses[0].MemberID != jieun.ID || v.Hypotheses[0].Days != 120 || v.Hypotheses[0].LastSupportAt == nil {
		t.Fatalf("hypotheses %+v", v.Hypotheses)
	}
	if v.Hypotheses[1].MemberID != narae.ID || v.Hypotheses[1].LastSupportAt != nil || v.Hypotheses[1].Days != 100 {
		t.Fatalf("judgment hypothesis %+v", v.Hypotheses[1])
	}
	// ④ 기록 안 한 면담: 오늘 ③ 과 같은 계산 — 어제 날짜의 가람 면담만.
	if len(v.Unrecorded) != 1 || v.Unrecorded[0].MeetingID != "p1" || v.Unrecorded[0].MemberID != garam.ID {
		t.Fatalf("unrecorded %+v", v.Unrecorded)
	}
	today, err := st.Today(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if un, _ := SplitPlanned(today.Planned, testNow); len(un) != len(v.Unrecorded) || un[0].MeetingID != v.Unrecorded[0].MeetingID {
		t.Fatalf("today unrecorded %+v vs reflect %+v", un, v.Unrecorded)
	}
	if v.Criteria.PolarityMinEvidence != ReflectPolarityMinEvidence || v.Criteria.HypothesisDays != DefaultReflectHypothesisDays {
		t.Fatalf("criteria %+v", v.Criteria)
	}
}

// 면담 기준은 신호 설정을 그대로 쓴다: 팀원별 덮어쓰기 배수가 바뀌면 돌아보기도 바뀐다.
func TestReflectMeetingsFollowSignalRule(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	_, _, narae := seedReflect(t, st)
	exec(t, st, `INSERT INTO signal_rules (rule_key, member_id, enabled, params, reason, updated_at) VALUES ('no_meeting', ?, 0, '{"factor":3}', '휴직 중', ?)`, narae.ID, day(0))
	v, err := st.Reflect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range v.Meetings {
		if m.MemberID == narae.ID {
			t.Fatalf("나래 30일 ≤ 14 × 3 = 42일인데 들어옴: %+v", m)
		}
	}
}

func TestReflectHypothesisDaysSetting(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	seedReflect(t, st)
	var inv *InvalidError
	if _, err := st.SetReflectHypothesisDays(ctx, 110, ""); !errors.As(err, &inv) {
		t.Fatalf("no reason err = %v", err)
	}
	if _, err := st.SetReflectHypothesisDays(ctx, MinReflectHypothesisDays-1, "너무 짧게"); !errors.As(err, &inv) {
		t.Fatalf("out of range err = %v", err)
	}
	got, err := st.SetReflectHypothesisDays(ctx, 110, "분기보다 조금 길게")
	if err != nil || got.HypothesisDays != 110 {
		t.Fatalf("set %+v %v", got, err)
	}
	v, err := st.Reflect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 110일 기준: 120일 전 가설만 남고 100일 된 내 판단 가설은 빠진다.
	if len(v.Hypotheses) != 1 || v.Hypotheses[0].Days != 120 || v.Criteria.HypothesisDays != 110 {
		t.Fatalf("after setting %+v %+v", v.Hypotheses, v.Criteria)
	}
	log, err := st.ListTuningLog(ctx, 10)
	if err != nil || len(log) == 0 || log[0].Target != SettingReflectHypothesisDays || !strings.Contains(*log[0].After, "110") {
		t.Fatalf("tuning log %+v %v", log, err)
	}
}

// 함께 일하지 않게 된 팀원은 돌아보기에 없다.
func TestReflectSkipsArchived(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	jieun, _, _ := seedReflect(t, st)
	exec(t, st, `UPDATE members SET archived_at = ? WHERE id = ?`, day(1), jieun.ID)
	v, err := st.Reflect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range v.Meetings {
		if m.MemberID == jieun.ID {
			t.Fatal("archived member in meetings")
		}
	}
	if len(v.Polarity) != 0 || len(v.PolarityHeld) != 0 {
		t.Fatalf("archived member polarity %+v %+v", v.Polarity, v.PolarityHeld)
	}
}
