package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/migrations"
)

// 015: 014 이전 근거·가설은 strength 로 채워지고, 표가 strength|caution 밖의 값을 막는다.
func TestPolarityMigrationDefaults(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "015" {
			b, _ := fs.ReadFile(migrations.Files, e.Name())
			before[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := st.Migrate(ctx, before); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	// 이 시점(014)의 members 표에 맞춰 직접 넣는다(016 의 github_login 은 아직 없다).
	m := Member{ID: "m-before-015"}
	exec(t, st, `INSERT INTO members (id, display_name, created_at, updated_at) VALUES (?, '지은', ?, ?)`, m.ID, day(30), day(30))
	seedEveryTable(t, st, m.ID, "a")
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var ev, hy string
	if err := st.DB().QueryRow(`SELECT polarity FROM evidence WHERE id = 'aev'`).Scan(&ev); err != nil || ev != PolarityStrength {
		t.Fatalf("old evidence polarity %q %v", ev, err)
	}
	if err := st.DB().QueryRow(`SELECT polarity FROM hypotheses WHERE id = 'ahy'`).Scan(&hy); err != nil || hy != PolarityStrength {
		t.Fatalf("old hypothesis polarity %q %v", hy, err)
	}
	if _, err := st.DB().Exec(`UPDATE evidence SET polarity = 'risk' WHERE id = 'aev'`); err == nil {
		t.Fatal("CHECK let an unknown polarity in")
	}
}

// 직접 기록·후보 승인 모두 근거의 구분을 저장하고, 새 가설은 근거의 구분을 따른다.
func TestEvidencePolarityStored(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	base := NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day, Mode: "did", Grade: "G1"}

	bad := base
	bad.Quote, bad.Polarity = "q", "risk"
	var inv *InvalidError
	if _, err := st.AddEvidence(ctx, bad); !errors.As(err, &inv) {
		t.Fatalf("unknown polarity err = %v", err)
	}

	c := base
	c.Quote, c.Polarity = "마감 이틀 전까지 공유하지 않음", PolarityCaution
	c.NewHypothesis, c.NewHypothesisStance = &NewHypothesis{Statement: "마감이 가까울 때 공유를 미룬다"}, "support"
	ev, err := st.AddEvidence(ctx, c)
	if err != nil || ev.Polarity != PolarityCaution {
		t.Fatalf("caution evidence %+v %v", ev, err)
	}
	h, err := getHypothesis(ctx, st.db, ev.Links[0].HypothesisID)
	if err != nil || h.Polarity != PolarityCaution {
		t.Fatalf("new hypothesis polarity %+v %v", h, err)
	}

	// 가설을 따로 고르면 그 구분이 이긴다(강점 근거로 주의할 점 가설을 세우는 경우).
	s := base
	s.Quote = "리뷰 요청에 그날 답함"
	s.NewHypothesis, s.NewHypothesisStance = &NewHypothesis{Statement: "리뷰 요청을 미루면 답이 늦어진다", Polarity: PolarityCaution}, "contradict"
	ev, err = st.AddEvidence(ctx, s)
	if err != nil || ev.Polarity != PolarityStrength {
		t.Fatalf("default evidence polarity %+v %v", ev, err)
	}
	if h, _ := getHypothesis(ctx, st.db, ev.Links[0].HypothesisID); h.Polarity != PolarityCaution {
		t.Fatalf("explicit hypothesis polarity %+v", h)
	}

	payload, _ := json.Marshal(map[string]any{"axisKey": "blocked", "quote": "후보 인용"})
	if err := st.ReplaceMeetingCandidates(ctx, m.ID, "m1", []NewCandidate{{Payload: payload}}, nil); err != nil {
		t.Fatal(err)
	}
	cands, _ := st.ListMeetingCandidates(ctx, "m1")
	approve := base
	approve.SourceKind, approve.Mode, approve.Grade, approve.Quote, approve.Polarity = "meeting", "said", "G2", "후보 인용", PolarityCaution
	if _, err := st.ApproveCandidate(ctx, cands[0].ID, ApproveInput{SourceID: "m1", Evidence: approve}); err != nil {
		t.Fatal(err)
	}
	cards, err := st.MemberProfile(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		for _, e := range card.Evidence {
			if e.Quote == "후보 인용" && e.Polarity != PolarityCaution {
				t.Fatalf("approved candidate polarity %+v", e)
			}
		}
	}
	sum, err := st.MemberSummary(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range sum.Axes {
		for _, line := range append(a.Known, a.Uncertain...) {
			if line.Polarity == PolarityCaution {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("summary lost the caution hypothesis: %+v", sum.Axes)
	}
}

// 2026-11-28 리드 결정: 이미 저장된 단정 문장(강점·주의할 점 모두)은 지우지 않고 읽을 때 표시만 한다.
func TestStoredJudgingSentencesAreMarked(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	add := func(quote, behavior, statement, polarity string) {
		t.Helper()
		b := behavior
		if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day,
			Mode: "did", Grade: "G1", Quote: quote, Behavior: &b, Polarity: polarity,
			NewHypothesis: &NewHypothesis{Statement: statement}, NewHypothesisStance: "support"}); err != nil {
			t.Fatal(err)
		}
	}
	add("q1", "꼼꼼하게 일한다", "마감 전에는 성실하다", PolarityStrength)
	add("q2", "마감 하루 전에 체크리스트를 공유함", "마감이 가까우면 체크리스트를 먼저 공유한다", PolarityStrength)
	add("q3", "게으르다", "마감 주에는 무책임하다", PolarityCaution)
	cards, err := st.MemberProfile(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	judging := map[string]bool{}
	for _, c := range cards {
		for _, h := range c.Hypotheses {
			judging[h.Statement] = h.Judging
		}
		for _, e := range c.Evidence {
			judging[*e.Behavior] = e.Judging
		}
	}
	want := map[string]bool{
		"꼼꼼하게 일한다": true, "마감 전에는 성실하다": true, "게으르다": true, "마감 주에는 무책임하다": true,
		"마감 하루 전에 체크리스트를 공유함": false, "마감이 가까우면 체크리스트를 먼저 공유한다": false,
	}
	for text, w := range want {
		if judging[text] != w {
			t.Errorf("%q judging = %v, want %v", text, judging[text], w)
		}
	}
	sum, _ := st.MemberSummary(ctx, m.ID)
	marked := 0
	for _, a := range sum.Axes {
		for _, line := range append(a.Known, a.Uncertain...) {
			if line.Judging {
				marked++
			}
		}
	}
	if marked != 2 {
		t.Fatalf("summary marked %d judging lines, want 2", marked)
	}
}
