package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/migrations"
)

// 설계 결정(2026-12-01): 해명이 붙은 주의할 점은 '사정 있음 — 확인 필요'로 따로 세고 주의할 점 개수에서 뺀다.
// 팀장이 올리면 그때부터 주의할 점으로 센다. 성향 화면·돌아보기(오늘의 돌아보기 수도 같은 원천)가 같은 기준.
func TestExplainedCautionCountsAfterConfirm(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	add := func(quote, polarity string, explained bool) Evidence {
		t.Helper()
		ev, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day,
			Mode: "did", Grade: "G1", Quote: quote, Polarity: polarity, Explained: explained})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	explained := add("막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다", PolarityCaution, true)
	add("마감 이틀 전까지 공유하지 않음", PolarityCaution, false)
	strength := add("리뷰 요청에 그날 답함", PolarityStrength, true) // 강점에는 해명 표시가 붙지 않는다
	if explained.ExplanationCheck == nil || *explained.ExplanationCheck != ExplanationPending || strength.ExplanationCheck != nil {
		t.Fatalf("explanation check: explained %v strength %v", explained.ExplanationCheck, strength.ExplanationCheck)
	}

	v := axisOf(t, st, m.ID, "blocked")
	if v.CautionCount != 1 || v.ExplainedCount != 1 || v.StrengthCount != 1 || v.EvidenceCount != 3 {
		t.Fatalf("before confirm: caution %d explained %d strength %d evidence %d", v.CautionCount, v.ExplainedCount, v.StrengthCount, v.EvidenceCount)
	}

	ev, err := st.ConfirmExplainedCaution(ctx, m.ID, explained.ID)
	if err != nil || ev.ExplanationCheck == nil || *ev.ExplanationCheck != ExplanationConfirmed {
		t.Fatalf("confirm %+v %v", ev, err)
	}
	if _, err := st.ConfirmExplainedCaution(ctx, m.ID, explained.ID); err != nil { // 두 번 눌러도 그대로
		t.Fatalf("confirm twice: %v", err)
	}
	v = axisOf(t, st, m.ID, "blocked")
	if v.CautionCount != 2 || v.ExplainedCount != 0 {
		t.Fatalf("after confirm: caution %d explained %d", v.CautionCount, v.ExplainedCount)
	}

	// 되돌리기: 다시 '사정 있음'으로, 개수에서 빠진다. 두 번 눌러도 그대로.
	if ev, err := st.UndoConfirmExplainedCaution(ctx, m.ID, explained.ID); err != nil || ev.ExplanationCheck == nil || *ev.ExplanationCheck != ExplanationPending {
		t.Fatalf("undo %+v %v", ev, err)
	}
	if _, err := st.UndoConfirmExplainedCaution(ctx, m.ID, explained.ID); err != nil {
		t.Fatalf("undo twice: %v", err)
	}
	if v = axisOf(t, st, m.ID, "blocked"); v.CautionCount != 1 || v.ExplainedCount != 1 {
		t.Fatalf("after undo: caution %d explained %d", v.CautionCount, v.ExplainedCount)
	}

	var inv *InvalidError
	if _, err := st.UndoConfirmExplainedCaution(ctx, m.ID, strength.ID); !errors.As(err, &inv) || inv.Msg.Key != "evidence.no_explanation" {
		t.Fatalf("undo without explanation: %v", err)
	}
	if _, err := st.ConfirmExplainedCaution(ctx, m.ID, strength.ID); !errors.As(err, &inv) || inv.Msg.Key != "evidence.no_explanation" {
		t.Fatalf("confirm without explanation: %v", err)
	}
	if _, err := st.ConfirmExplainedCaution(ctx, "other", explained.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other member: %v", err)
	}
}

// 돌아보기 '강점만·주의할 점만' 집계: 확인을 기다리는 주의할 점은 주의할 점으로 세지 않는다.
func TestReflectPolaritySkipsExplainedCaution(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	for _, q := range []string{"그날 답함 1", "그날 답함 2", "그날 답함 3", "그날 답함 4"} {
		if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day,
			Mode: "did", Grade: "G1", Quote: q, Polarity: PolarityStrength}); err != nil {
			t.Fatal(err)
		}
	}
	ex, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day,
		Mode: "did", Grade: "G1", Quote: "사흘 동안 답하지 않음", Polarity: PolarityCaution, Explained: true})
	if err != nil {
		t.Fatal(err)
	}
	skewed := func() []ReflectPolarity {
		t.Helper()
		v, err := st.Reflect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v.Polarity
	}
	if p := skewed(); len(p) != 1 || p[0].Caution != 0 || p[0].Strength != 4 {
		t.Fatalf("pending explained caution counted: %+v", p)
	}
	if _, err := st.ConfirmExplainedCaution(ctx, m.ID, ex.ID); err != nil {
		t.Fatal(err)
	}
	if p := skewed(); len(p) != 0 {
		t.Fatalf("after confirm the axis has both sides: %+v", p)
	}
}

// 021: 이미 승인된 주의할 점 중 상황에 본인 설명 라벨이 붙은 것은 확인 필요로 돌린다. 강점·라벨 없는 것은 그대로.
func TestExplanationCheckMigrationBackfill(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "021" {
			b, _ := fs.ReadFile(migrations.Files, e.Name())
			before[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := st.Migrate(ctx, before); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	d := day(10)
	exec(t, st, `INSERT INTO members (id, display_name, created_at, updated_at) VALUES ('m1', '지은', ?, ?)`, d, d)
	rows := []struct{ id, polarity, situation string }{
		{"ko", "caution", "장애 대응이 2번 끼어든 스프린트 · 본인 설명: “본인은 장애 대응이 2번 끼어들었다고 설명했다.”"},
		{"ko-sensitive", "caution", "본인 설명 있음(민감 내용이라 기록에서 확인)"},
		{"en", "caution", "Their explanation: “⟦P3⟧ said the platform team pulled ⟦P3⟧ onto an outage.”"},
		{"plain", "caution", "마감 주간"},
		{"strength", "strength", "본인 설명: “다른 팀이 기다리고 있어서 서둘렀다고 했다.”"},
	}
	for _, r := range rows {
		exec(t, st, `INSERT INTO evidence (id, member_id, axis_key, source_kind, observed_at, mode, grade, quote, situation, polarity, created_at)
			VALUES (?, 'm1', 'blocked', 'manual', ?, 'did', 'G1', '인용', ?, ?, ?)`, r.id, d, r.situation, r.polarity, d)
	}
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"ko": "pending", "ko-sensitive": "pending", "en": "pending", "plain": "", "strength": ""}
	for id, w := range want {
		var got sql.NullString
		if err := st.DB().QueryRow(`SELECT explanation_check FROM evidence WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got.String != w {
			t.Errorf("%s: explanation_check %q, want %q", id, got.String, w)
		}
	}
	if _, err := st.DB().Exec(`UPDATE evidence SET explanation_check = 'maybe' WHERE id = 'plain'`); err == nil {
		t.Fatal("CHECK let an unknown explanation_check in")
	}
}
