package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

func intp(v int) *int { return &v }

func newCheck(axis string, level *int, daysAgo int) NewStateCheck {
	return NewStateCheck{AxisKey: axis, ObservedAt: day(daysAgo), Level: level, BasisNote: "데일리에서 장애 대응 3일째", BasisMode: "did", SourceKind: "observation"}
}

func stateMember(t *testing.T, st *SQLiteStore) Member {
	t.Helper()
	m, err := st.CreateMember(context.Background(), NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func currentOf(t *testing.T, st *SQLiteStore, memberID string, axis signals.StateAxis) signals.CurrentValue {
	t.Helper()
	rows, err := st.ListStateChecks(context.Background(), memberID)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := SignalChecks(rows)
	if err != nil {
		t.Fatal(err)
	}
	return signals.Current(cs, axis, testNow, 0)
}

func TestStateCheckValidation(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	bad := []NewStateCheck{
		{AxisKey: "st_stress", ObservedAt: day(0), Level: intp(6), BasisNote: "x", BasisMode: "did", SourceKind: "manual"},
		{AxisKey: "st_stress", ObservedAt: day(0), Level: intp(3), BasisNote: " ", BasisMode: "did", SourceKind: "manual"},
		{AxisKey: "st_stress", ObservedAt: day(0), Level: intp(3), BasisNote: "x", BasisMode: "felt", SourceKind: "manual"},
		{AxisKey: "intake", ObservedAt: day(0), Level: intp(3), BasisNote: "x", BasisMode: "did", SourceKind: "manual"},
		{AxisKey: "st_stress", ObservedAt: day(0), Level: intp(3), BasisNote: "x", BasisMode: "did", SourceKind: "candidate"},
	}
	for i, c := range bad {
		var inv *InvalidError
		if _, err := st.CreateStateChecks(ctx, m.ID, []NewStateCheck{c}); !errors.As(err, &inv) {
			t.Fatalf("case %d: err %v, want InvalidError", i, err)
		}
	}
	// A failing check in a batch stores nothing.
	if _, err := st.CreateStateChecks(ctx, m.ID, []NewStateCheck{newCheck("st_energy", intp(3), 0), bad[0]}); err == nil {
		t.Fatal("batch with a bad check must fail")
	}
	if rows, _ := st.ListStateChecks(ctx, m.ID); len(rows) != 0 {
		t.Fatalf("rows %d after failed batch, want 0", len(rows))
	}
}

// S6.5-1: 최신 · 덮어쓰기 · 제외 · 되살리기 · 오래됨 → signals.Current.
func TestStateCurrentValueRules(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	cs, err := st.CreateStateChecks(ctx, m.ID, []NewStateCheck{newCheck("st_energy", intp(3), 10), newCheck("st_energy", intp(2), 3)})
	if err != nil {
		t.Fatal(err)
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Check.Level != 2 || cv.Stale {
		t.Fatalf("latest: %+v", cv)
	}
	if _, err := st.OverrideStateCheck(ctx, cs[1].ID, StateCheckEdit{Level: intp(3), BasisNote: "늦게 온 것뿐", BasisMode: "said"}); err == nil {
		t.Fatal("override without a reason must fail")
	}
	fixed, err := st.OverrideStateCheck(ctx, cs[1].ID, StateCheckEdit{Level: intp(3), BasisNote: "늦게 온 것뿐", BasisMode: "said", Reason: "그날만 늦게 왔다고 함"})
	if err != nil {
		t.Fatal(err)
	}
	if fixed.ObservedAt != cs[1].ObservedAt || deref(fixed.SupersedesID) != cs[1].ID {
		t.Fatalf("override row %+v", fixed)
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Check.ID != fixed.ID || cv.Check.Level != 3 {
		t.Fatalf("after override: %+v", cv)
	}
	if _, err := st.OverrideStateCheck(ctx, cs[1].ID, StateCheckEdit{Level: intp(1), BasisNote: "x", BasisMode: "did", Reason: "r"}); err == nil {
		t.Fatal("overriding a superseded row must fail")
	}
	if rows, _ := st.ListStateChecks(ctx, m.ID); len(rows) != 3 {
		t.Fatalf("history rows %d, want 3 (original kept)", len(rows))
	}
	if _, err := st.SetStateCheckExcluded(ctx, fixed.ID, true, ""); err == nil {
		t.Fatal("exclude without a reason must fail")
	}
	if _, err := st.SetStateCheckExcluded(ctx, fixed.ID, true, "다른 팀원과 헷갈림"); err != nil {
		t.Fatal(err)
	}
	// The override is excluded and its original stays superseded: the 10-day-old check is current.
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Check.ID != cs[0].ID {
		t.Fatalf("after exclude: %+v", cv)
	}
	if _, err := st.SetStateCheckExcluded(ctx, fixed.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Check.ID != fixed.ID {
		t.Fatalf("after restore: %+v", cv)
	}
	old, _ := st.CreateStateChecks(ctx, m.ID, []NewStateCheck{newCheck("st_engagement", nil, 25)})
	if cv := currentOf(t, st, m.ID, signals.AxisEngagement); !cv.Stale || cv.Check.Known() || cv.Check.ID != old[0].ID {
		t.Fatalf("stale '모름': %+v", cv)
	}
}

func addStateCandidate(t *testing.T, st *SQLiteStore, memberID string) StateCandidate {
	t.Helper()
	ctx := context.Background()
	mt, err := st.CreateMeetingRecord(ctx, memberID, day(1), "요즘 장애 당번이 겹쳐서 잠을 못 잤다고 함")
	if err != nil {
		t.Fatal(err)
	}
	err = st.inTx(ctx, func(tx *sql.Tx) error {
		return st.insertStateCandidate(ctx, tx, memberID, mt.ID, NewStateCandidate{AxisKey: "st_energy", Quote: "잠을 못 잤다고 함", QuoteKind: "self_report"})
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := st.ListPendingStateCandidates(ctx, memberID)
	if err != nil || len(cands) != 1 {
		t.Fatalf("candidates %v %v", cands, err)
	}
	return cands[0]
}

// S6.5-2: a candidate is nowhere until the user picks a level.
func TestStateCandidateUnusedUntilConfirmed(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	c := addStateCandidate(t, st, m.ID)
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Found {
		t.Fatalf("pending candidate became a current value: %+v", cv)
	}
	tl, err := st.StateTimeline(ctx, m.ID, 28)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range tl.Series {
		if len(s.Segments)+len(s.Unknown) != 0 {
			t.Fatalf("pending candidate drawn: %+v", s)
		}
	}
	if _, err := st.ConfirmStateCandidate(ctx, c.ID, StateCandidateConfirm{Level: intp(0), BasisNote: "x", BasisMode: "said"}); err == nil {
		t.Fatal("confirm without a level must fail")
	}
	got, err := st.ConfirmStateCandidate(ctx, c.ID, StateCandidateConfirm{Level: intp(2), BasisNote: "잠을 못 잤다고 함", BasisMode: "said"})
	if err != nil {
		t.Fatal(err)
	}
	if got.SourceKind != "candidate" || deref(got.CandidateID) != c.ID || got.ObservedAt != day(1) {
		t.Fatalf("confirmed row %+v", got)
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Check.Level != 2 {
		t.Fatalf("confirmed value %+v", cv)
	}
	if _, err := st.DiscardStateCandidate(ctx, c.ID); err == nil {
		t.Fatal("deciding twice must fail")
	}
}

// 모름 승인: level NULL 로 저장되고(수동 체크의 모름과 같음), 현재값은 '모름'이 된다.
func TestStateCandidateConfirmUnknown(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	c := addStateCandidate(t, st, m.ID)
	got, err := st.ConfirmStateCandidate(ctx, c.ID, StateCandidateConfirm{Level: nil, BasisNote: "잠을 못 잤다고 함", BasisMode: "said"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Level != nil || got.SourceKind != "candidate" || deref(got.CandidateID) != c.ID {
		t.Fatalf("unknown row %+v", got)
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); !cv.Found || cv.Check.Known() || cv.Check.ID != got.ID {
		t.Fatalf("current %+v", cv)
	}
}

// 되돌리기: 확정은 만든 체크를 지우고 pending, 버림은 pending, 두 번째는 아무 일도 없다, 고친 체크는 막는다.
func TestUndoStateCandidate(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	c := addStateCandidate(t, st, m.ID)
	checks := func() int {
		rows, err := st.ListStateChecks(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	if _, err := st.UndoStateCandidate(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id: %v, want ErrNotFound", err)
	}

	// 확정 → 되돌리기: 체크가 사라지고 후보가 다시 대기.
	if _, err := st.ConfirmStateCandidate(ctx, c.ID, StateCandidateConfirm{Level: intp(2), BasisNote: "잠을 못 잤다고 함", BasisMode: "said"}); err != nil {
		t.Fatal(err)
	}
	got, err := st.UndoStateCandidate(ctx, c.ID)
	if err != nil || got.State != StateCandidatePending || got.DecidedAt != nil || checks() != 0 {
		t.Fatalf("undo confirm: %+v %v checks=%d", got, err, checks())
	}
	if cv := currentOf(t, st, m.ID, signals.AxisEnergy); cv.Found {
		t.Fatalf("undone check still current: %+v", cv)
	}
	// 두 번째 되돌리기: 이미 대기라 그대로(오류 없음, 체크도 그대로 0).
	if got, err := st.UndoStateCandidate(ctx, c.ID); err != nil || got.State != StateCandidatePending || checks() != 0 {
		t.Fatalf("undo twice: %+v %v", got, err)
	}

	// 버림 → 되돌리기: 대기로, 체크는 만든 적 없음. 다시 확정할 수 있다.
	if _, err := st.DiscardStateCandidate(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := st.UndoStateCandidate(ctx, c.ID); err != nil || got.State != StateCandidatePending || checks() != 0 {
		t.Fatalf("undo discard: %+v %v", got, err)
	}
	first, err := st.ConfirmStateCandidate(ctx, c.ID, StateCandidateConfirm{Level: nil, BasisNote: "잘 모르겠다고 함", BasisMode: "said"})
	if err != nil || checks() != 1 {
		t.Fatalf("reconfirm: %+v %v", first, err)
	}

	// 고친 체크는 되돌릴 수 없다(이력을 지우지 않는다).
	if _, err := st.OverrideStateCheck(ctx, first.ID, StateCheckEdit{Level: intp(3), BasisNote: "정정", BasisMode: "said", Reason: "본인이 정정"}); err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	if _, err := st.UndoStateCandidate(ctx, c.ID); !errors.As(err, &inv) || checks() != 2 {
		t.Fatalf("undo after fix: %v checks=%d", err, checks())
	}
	if cands, _ := st.ListMeetingStateCandidates(ctx, c.SourceID); len(cands) != 1 || cands[0].State != StateCandidateConfirmed {
		t.Fatalf("candidate after refused undo: %+v", cands)
	}
}

// 단계 6.5 검증: two stored checks with a sharp drop raise state_drop at
// 보통 and nothing at 둔감 (signals.Evaluate on the stored checks).
func TestStateDropFromStoredChecksFollowsPreset(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	if _, err := st.CreateStateChecks(ctx, m.ID, []NewStateCheck{newCheck("st_stress", intp(2), 9), newCheck("st_stress", intp(4), 2)}); err != nil {
		t.Fatal(err)
	}
	drops := func() int {
		sigs, err := st.StateSignalPreview(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, s := range sigs {
			if s.Rule == signals.RuleStateDrop {
				n++
			}
		}
		return n
	}
	if n := drops(); n != 1 {
		t.Fatalf("보통 (no rows yet): state_drop %d, want 1", n)
	}
	if _, err := st.ApplySignalPreset(ctx, signals.PresetInsensitive, "첫 검증 2주차 조정"); err != nil {
		t.Fatal(err)
	}
	if n := drops(); n != 0 {
		t.Fatalf("둔감: state_drop %d, want 0", n)
	}
	if _, err := st.ApplySignalPreset(ctx, signals.PresetNormal, ""); err != nil {
		t.Fatal(err)
	}
	if n := drops(); n != 1 {
		t.Fatalf("보통: state_drop %d, want 1", n)
	}
	// A member override (reason required) beats the preset.
	off := signals.Rule{Enabled: false, Params: signals.Params{Step: 2, MaxGapDays: 21}}
	if _, err := st.SetSignalRule(ctx, signals.RuleStateDrop, m.ID, off, ""); err == nil {
		t.Fatal("override without a reason must fail")
	}
	if _, err := st.SetSignalRule(ctx, signals.RuleStateDrop, m.ID, off, "원래 기복이 큼, 본인 말"); err != nil {
		t.Fatal(err)
	}
	if n := drops(); n != 0 {
		t.Fatalf("override off: state_drop %d, want 0", n)
	}
	log, err := st.ListTuningLog(ctx, 0)
	if err != nil || len(log) != 3 {
		t.Fatalf("tuning log %d rows (%v), want 3", len(log), err)
	}
}

func TestSignalSettingsRoundTrip(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	s, err := st.SignalSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Preset != "normal" || len(s.Base) != len(signals.AllRules) || !s.StateLink.Enabled || s.StateLink.SigmaFactor != 1.3 {
		t.Fatalf("defaults %+v", s)
	}
	r := signals.Rule{Enabled: true, Params: signals.Params{N: 3}}
	if s, err = st.SetSignalRule(ctx, signals.RuleStateLowStreak, "", r, "기복이 큰 팀"); err != nil {
		t.Fatal(err)
	}
	if s.Preset != PresetCustom {
		t.Fatalf("preset %s, want custom after a base change", s.Preset)
	}
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_rules WHERE rule_key = 'state_low_streak' AND member_id IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("base rows %d (%v), want exactly 1", n, err)
	}
	if _, err := st.SetSignalRule(ctx, signals.RuleStateDrop, "", signals.Rule{Enabled: true, Params: signals.Params{Step: 9, MaxGapDays: 21}}, "x"); err == nil {
		t.Fatal("step 9 must be rejected")
	}
	if _, err := st.SetStateLink(ctx, StateLinkSetting{Enabled: true, SigmaFactor: 0.8}, "x"); err == nil {
		t.Fatal("a narrowing factor must be rejected")
	}
	link, err := st.SetStateLink(ctx, StateLinkSetting{Enabled: false, SigmaFactor: 1.5}, "이번 분기는 끔")
	if err != nil || link.Enabled || link.SigmaFactor != 1.5 {
		t.Fatalf("state link %+v %v", link, err)
	}
}

// S6.5-4: default-valued weights change nothing; real changes reach the
// confidence and the selection importance.
func TestAxisWeightsDefaultsKeepResults(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	h, err := st.AddHypothesis(ctx, m.ID, "feedback", NewHypothesis{Statement: "피드백은 글로 먼저 받기를 바란다"})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []int{1, 2} {
		if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "feedback", SourceKind: "meeting", ObservedAt: day(d),
			Mode: "said", Grade: "G4", Quote: "글이 편해요", Links: []EvidenceLink{{HypothesisID: h.ID, Stance: "support"}}}); err != nil {
			t.Fatal(err)
		}
	}
	before := axisOf(t, st, m.ID, "feedback")
	one := 1.0
	if _, err := st.SetAxisWeight(ctx, "feedback", "", persona.AxisWeight{Importance: &one, GradeWeights: persona.DefaultGradeWeights()}, "기본값 확인"); err != nil {
		t.Fatal(err)
	}
	if after := axisOf(t, st, m.ID, "feedback"); after.Confidence != before.Confidence || before.Confidence != persona.Low {
		t.Fatalf("default weights moved the card: %s → %s", before.Confidence, after.Confidence)
	}
	if _, err := st.SetAxisWeight(ctx, "feedback", "", persona.AxisWeight{GradeWeights: map[persona.Grade]float64{persona.G4: 0.8}}, "선호가 답인 축"); err != nil {
		t.Fatal(err)
	}
	if got := axisOf(t, st, m.ID, "feedback").Confidence; got != persona.Medium {
		t.Fatalf("G4 0.8: %s, want medium", got)
	}
	imp, err := importances(ctx, st.db, m.ID)
	if err != nil || imp["feedback"] != 1 {
		t.Fatalf("importance %v %v", imp, err)
	}
	two := 2.5
	if _, err := st.SetAxisWeight(ctx, "feedback", m.ID, persona.AxisWeight{Importance: &two}, "이번 분기 피드백 중요"); err != nil {
		t.Fatal(err)
	}
	if imp, _ = importances(ctx, st.db, m.ID); imp["feedback"] != 2.5 {
		t.Fatalf("member importance %v", imp["feedback"])
	}
	if _, err := st.SetAxisWeight(ctx, "st_stress", "", persona.AxisWeight{Importance: &two}, "x"); err == nil {
		t.Fatal("state axes have no weights")
	}
	if _, err := st.SetAxisWeight(ctx, "feedback", "", persona.AxisWeight{GradeWeights: map[persona.Grade]float64{"G9": 1}}, "x"); err == nil {
		t.Fatal("unknown grade must be rejected")
	}
	w, err := st.ResetAxisWeights(ctx, "기본값으로")
	if err != nil || len(w.Rows) != 1 || w.Rows[0].AxisKey != "channel" || w.Rows[0].GradeWeights[persona.G4] != 0.8 {
		t.Fatalf("reset %+v %v", w, err)
	}
}

func TestInterventionCRUD(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := stateMember(t, st)
	if _, err := st.CreateIntervention(ctx, NewIntervention{MemberID: m.ID, Kind: "nap", Summary: "x", StartedOn: day(3)}); err == nil {
		t.Fatal("unknown kind must fail")
	}
	end := day(5)
	if _, err := st.CreateIntervention(ctx, NewIntervention{MemberID: m.ID, Kind: "rest", Summary: "x", StartedOn: day(3), EndedOn: &end}); err == nil {
		t.Fatal("end before start must fail")
	}
	iv, err := st.CreateIntervention(ctx, NewIntervention{MemberID: m.ID, Kind: "reduce_load", Summary: "리뷰 당번 빼기", StartedOn: day(3)})
	if err != nil {
		t.Fatal(err)
	}
	now := day(0)
	note := "본인은 숨 돌릴 틈이 생겼다고 함"
	iv, err = st.UpdateIntervention(ctx, iv.ID, InterventionPatch{EndedOn: &now, Reflection: &note})
	if err != nil || deref(iv.EndedOn) != now || deref(iv.Reflection) != note {
		t.Fatalf("update %+v %v", iv, err)
	}
	if err := st.DeleteIntervention(ctx, iv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetIntervention(ctx, iv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}
