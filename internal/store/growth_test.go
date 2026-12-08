package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQuarterOf(t *testing.T) {
	for in, want := range map[string][3]string{
		"2026-11-25": {"2026-Q4", "2026-10-01", "2026-12-31"},
		"2026-01-01": {"2026-Q1", "2026-01-01", "2026-03-31"},
		"2026-06-30": {"2026-Q2", "2026-04-01", "2026-06-30"},
		"2026-07-01": {"2026-Q3", "2026-07-01", "2026-09-30"},
	} {
		d, _ := time.Parse(time.DateOnly, in)
		if k, f, to := quarterOf(d); [3]string{k, f, to} != want {
			t.Errorf("%s → %s %s %s, want %v", in, k, f, to, want)
		}
	}
}

// 성장 기록(027): 목표 없음 → 밀어줄 방향을 함께 줌 → 목표 저장(분기마다 하나, 다시 저장하면 고침) →
// 기록 더하기 → 근거 나누기(주의할 점 → 어려웠던 것, 행동 강점 → 해낸 것, 말 강점·제외·지난 분기는 뺌) → 기록 지우기.
func TestGrowthFlow(t *testing.T) {
	st := migrated(t) // 오늘 = 2026-11-25 → 2026-Q4
	ctx := context.Background()
	a := newMember(t, st, "지은", 30)
	b := newMember(t, st, "민수", 30)

	g, err := st.GetGrowth(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.Quarter != "2026-Q4" || g.From != "2026-10-01" || g.To != "2026-12-31" || g.Goal != nil || g.Push != nil || len(g.Items) != 0 {
		t.Fatalf("empty growth %+v", g)
	}
	if _, err := st.GetGrowth(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}

	d := day(3)
	exec(t, st, `INSERT INTO member_portraits (member_id, push_title, push_body, push_origin, updated_at) VALUES (?, '설계 리뷰를 맡겨 보기', '작은 기능부터', 'ai', ?)`, a.ID, d)
	if g, _ = st.GetGrowth(ctx, a.ID); g.Push == nil || g.Push.Title != "설계 리뷰를 맡겨 보기" || g.Push.Body != "작은 기능부터" {
		t.Fatalf("push %+v", g.Push)
	}

	if g, err = st.SetGrowthGoal(ctx, a.ID, "결제 설계 리뷰 주도", "분기 안에 두 번"); err != nil || g.Goal == nil || g.Goal.Title != "결제 설계 리뷰 주도" {
		t.Fatalf("set goal %+v %v", g.Goal, err)
	}
	if g, err = st.SetGrowthGoal(ctx, a.ID, "결제 설계 리뷰 주도하기", ""); err != nil || g.Goal.Title != "결제 설계 리뷰 주도하기" || g.Goal.Body != "" {
		t.Fatalf("update goal %+v %v", g.Goal, err)
	}
	var goals int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM growth_goals WHERE member_id = ?`, a.ID).Scan(&goals); err != nil || goals != 1 {
		t.Fatalf("goals %d %v", goals, err)
	}
	if _, err := st.SetGrowthGoal(ctx, "nope", "x", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("goal unknown member: %v", err)
	}

	if g, err = st.AddGrowthNote(ctx, a.ID, NewGrowthNote{Kind: GrowthThanks, Text: "온콜 도와줘서 고맙다는 말 3건"}); err != nil {
		t.Fatal(err)
	}
	if len(g.Items) != 1 || g.Items[0].Kind != GrowthThanks || g.Items[0].On != "2026-11-25" || g.Items[0].Origin != GrowthFromNote || g.Items[0].Source != "m" {
		t.Fatalf("note %+v", g.Items)
	}
	note := g.Items[0].ID
	if _, err := st.AddGrowthNote(ctx, a.ID, NewGrowthNote{Kind: "score", Text: "x"}); invalidKey(err) != "growth.bad_kind" {
		t.Fatalf("bad kind: %v", err)
	}
	if _, err := st.AddGrowthNote(ctx, "nope", NewGrowthNote{Kind: GrowthDid, Text: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("note unknown member: %v", err)
	}

	ev := func(id, member, observed, mode, polarity, source string, explanation any, excluded any) {
		exec(t, st, `INSERT INTO evidence (id, member_id, axis_key, source_kind, observed_at, mode, grade, quote, polarity, explanation_check, excluded_at, created_at)
			VALUES (?, ?, 'intake', ?, ?, ?, 'G1', ?, ?, ?, ?, ?)`, id, member, source, observed, mode, "인용 "+id, polarity, explanation, excluded, d)
	}
	ev("e-did", a.ID, "2026-11-20T09:00:00Z", "did", PolarityStrength, "slack", nil, nil)
	ev("e-hard", a.ID, "2026-12-31T23:00:00Z", "did", PolarityCaution, "meeting", nil, nil)
	ev("e-said", a.ID, "2026-11-21T09:00:00Z", "said", PolarityStrength, "meeting", nil, nil)
	ev("e-pending", a.ID, "2026-11-22T09:00:00Z", "did", PolarityCaution, "meeting", ExplanationPending, nil)
	ev("e-excluded", a.ID, "2026-11-23T09:00:00Z", "did", PolarityStrength, "meeting", nil, d)
	ev("e-old", a.ID, "2026-09-30T09:00:00Z", "did", PolarityStrength, "meeting", nil, nil)
	ev("e-other", b.ID, "2026-11-20T09:00:00Z", "did", PolarityStrength, "meeting", nil, nil)

	g, err = st.GetGrowth(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range g.Items {
		got[it.ID] = it.Kind
	}
	want := map[string]string{note: GrowthThanks, "e-did": GrowthDid, "e-hard": GrowthHard}
	if len(got) != len(want) {
		t.Fatalf("items %+v", g.Items)
	}
	for id, k := range want {
		if got[id] != k {
			t.Errorf("%s → %q, want %q (%+v)", id, got[id], k, g.Items)
		}
	}
	if g.Items[0].ID != "e-hard" || g.Items[0].On != "2026-12-31" || g.Items[0].AxisKey == nil || *g.Items[0].AxisKey != "intake" {
		t.Fatalf("newest first %+v", g.Items[0])
	}
	for _, it := range g.Items {
		if it.ID == "e-did" && (it.Source != "s" || it.Origin != GrowthFromEvidence || it.Text != "인용 e-did") {
			t.Fatalf("slack evidence %+v", it)
		}
	}

	if err := st.DeleteGrowthNote(ctx, b.ID, note); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other member's note: %v", err)
	}
	if err := st.DeleteGrowthNote(ctx, a.ID, note); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteGrowthNote(ctx, a.ID, note); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	if g, _ = st.GetGrowth(ctx, b.ID); g.Goal != nil || len(g.Items) != 1 {
		t.Fatalf("other member %+v", g)
	}
}
