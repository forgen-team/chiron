package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/migrations"
)

var testNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func migrated(t *testing.T) *SQLiteStore {
	t.Helper()
	st, _ := open(t)
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	return st
}

func day(daysAgo int) string {
	return formatTime(testNow.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour))
}

func TestInitSeedsAxes(t *testing.T) {
	st := migrated(t)
	axes, err := st.ListAxes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var trait, state, sensitive []string
	for _, a := range axes {
		if a.Kind == AxisTrait {
			trait = append(trait, a.Key)
		} else {
			state = append(state, a.Key)
		}
		if a.Sensitive {
			sensitive = append(sensitive, a.Key)
		}
	}
	if got := strings.Join(trait, ","); got != "intake,blocked,feedback,motivation_drivers,stress_signs,channel" {
		t.Fatalf("trait axes %s", got)
	}
	if got := strings.Join(state, ","); got != "st_stress,st_motivation,st_energy,st_engagement" {
		t.Fatalf("state axes %s", got)
	}
	if got := strings.Join(sensitive, ","); got != "motivation_drivers,stress_signs,st_stress,st_motivation,st_energy,st_engagement" {
		t.Fatalf("sensitive axes %s", got)
	}
	var tables int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name != 'schema_migrations'`).Scan(&tables); err != nil || tables != 55 {
		t.Fatalf("tables %d (%v), want the 27 + slack_pulls·slack_messages (009) + judgment_checks·judgment_findings (010) + collector_tokens (012) + slack_people·slack_mentions (014) + cx_features·cx_prs·cx_pr_authors·cx_feedback (016) + calendar_events (019) + member_portraits·portrait_items (022) + activity_daily (023) + activity_events·backfill_requests·activity_sync (024) + meeting_topics·meeting_agenda_checks (025) + promises (026) + growth_goals·growth_notes (027) + slack_resume (028) + pseudonym_slack_skips·masked_words (030) + code_host_catalog·code_host_catalog_sync (031)", tables, err)
	}
}

func TestMemberCRUDAndCascade(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	role := "백엔드"
	b, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", Role: &role, MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, NewMember{DisplayName: "민수", MeetingCadenceDays: 7, FocusHoursPerDay: 5}); err != nil {
		t.Fatal(err)
	}
	if len(b.ID) != 26 || b.PrinciplesAckAt == nil || *b.Role != "백엔드" {
		t.Fatalf("created %+v", b)
	}
	list, err := st.ListMembers(ctx)
	if err != nil || len(list) != 2 || list[0].DisplayName != "민수" {
		t.Fatalf("list by name: %+v %v", list, err)
	}

	empty, archived, cadence := "", true, 21
	up, err := st.UpdateMember(ctx, b.ID, MemberPatch{Role: &empty, Archived: &archived, MeetingCadenceDays: &cadence})
	if err != nil || up.Role != nil || up.ArchivedAt == nil || up.MeetingCadenceDays != 21 || up.DisplayName != "지은" {
		t.Fatalf("update %+v %v", up, err)
	}
	if _, err := st.UpdateMember(ctx, "missing", MemberPatch{Role: &empty}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}

	if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: b.ID, AxisKey: "intake", SourceKind: "manual", ObservedAt: day(1),
		Mode: "did", Grade: "G1", Quote: "질문 7개를 정리해 왔다",
		NewHypothesis: &NewHypothesis{Statement: "범위가 열린 일을 받으면 질문 목록을 먼저 만든다"}, NewHypothesisStance: "support"}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMember(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"evidence", "hypotheses", "hypothesis_evidence"} {
		var n int
		if err := st.DB().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s rows after delete: %d (%v)", table, n, err)
		}
	}
	if err := st.DeleteMember(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func axisOf(t *testing.T, st *SQLiteStore, memberID, key string) AxisView {
	t.Helper()
	axes, err := st.MemberProfile(context.Background(), memberID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range axes {
		if a.Key == key {
			return a
		}
	}
	t.Fatalf("axis %s missing", key)
	return AxisView{}
}

// The stage-1 check: manual evidence alone moves an axis card
// through the five values by the rules, and the cache follows.
func TestManualEvidenceMovesTheAxisCard(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	if got := axisOf(t, st, m.ID, "blocked").Confidence; got != persona.Unknown {
		t.Fatalf("no hypothesis: %s", got)
	}
	h, err := st.AddHypothesis(ctx, m.ID, "blocked", NewHypothesis{Statement: "막히면 반나절 안에 묻는다"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(grade, mode, stance string, daysAgo int) {
		t.Helper()
		if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day(daysAgo),
			Mode: mode, Grade: grade, Quote: "q", Links: []EvidenceLink{{HypothesisID: h.ID, Stance: stance}}}); err != nil {
			t.Fatal(err)
		}
	}
	// day(n) is midnight n days back, testNow is 09:00: ages are n+0.375 days.
	steps := []struct {
		grade, mode, stance string
		daysAgo             int
		want                persona.Level
	}{
		{"G4", "said", "support", 10, persona.Unknown},    // S+ 0.48: decayed below 0.5
		{"G2", "said", "support", 5, persona.Low},         // S+ 1.17
		{"G1", "did", "support", 3, persona.Medium},       // S+ 2.15
		{"G1", "did", "support", 2, persona.High},         // S+ 3.14
		{"G1", "did", "contradict", 1, persona.High},      // S- 0.99 < 0.4·S+ 1.26
		{"G2", "said", "contradict", 0, persona.Conflict}, // S- 1.69
	}
	for _, s := range steps {
		add(s.grade, s.mode, s.stance, s.daysAgo)
		a := axisOf(t, st, m.ID, "blocked")
		if a.Confidence != s.want {
			t.Fatalf("after %s %s %s: %s, want %s", s.grade, s.mode, s.stance, a.Confidence, s.want)
		}
		var cached string
		if err := st.DB().QueryRow(`SELECT confidence FROM hypotheses WHERE id = ?`, h.ID).Scan(&cached); err != nil || cached != string(s.want) {
			t.Fatalf("cache %s (%v), want %s", cached, err, s.want)
		}
	}
	a := axisOf(t, st, m.ID, "blocked")
	if !a.SaidDidConflict || a.EvidenceCount != 6 || a.SaidCount != 3 || a.DidCount != 3 {
		t.Fatalf("conflict card %+v", a)
	}

	// Excluding the newest contradiction drops S- back under the ratio; restoring it brings the conflict back.
	contra := a.Evidence[0]
	if _, err := st.SetEvidenceExcluded(ctx, m.ID, contra.ID, true, ptr("다른 팀원과 헷갈림")); err != nil {
		t.Fatal(err)
	}
	if got := axisOf(t, st, m.ID, "blocked"); got.Confidence != persona.High || got.EvidenceCount != 5 {
		t.Fatalf("after exclude: %s (%d evidence)", got.Confidence, got.EvidenceCount)
	}
	if _, err := st.SetEvidenceExcluded(ctx, m.ID, contra.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := axisOf(t, st, m.ID, "blocked").Confidence; got != persona.Conflict {
		t.Fatalf("after restore: %s", got)
	}
}

func TestChannelAxisWeighsPreferenceMore(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "하늘", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	for _, axis := range []string{"channel", "feedback"} {
		h, err := st.AddHypothesis(ctx, m.ID, axis, NewHypothesis{Statement: "급하지 않은 건 글로 받기를 바란다"})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range []int{1, 2} {
			if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: axis, SourceKind: "meeting", ObservedAt: day(d),
				Mode: "said", Grade: "G4", Quote: "글이 편해요", Links: []EvidenceLink{{HypothesisID: h.ID, Stance: "support"}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// G4 0.8 on channel: 1.6 → medium. Default 0.5 on feedback: 1.0 → low.
	if got := axisOf(t, st, m.ID, "channel").Confidence; got != persona.Medium {
		t.Fatalf("channel %s, want medium", got)
	}
	if got := axisOf(t, st, m.ID, "feedback").Confidence; got != persona.Low {
		t.Fatalf("feedback %s, want low", got)
	}
}

func TestEvidenceRejectsBadReferences(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a, _ := st.CreateMember(ctx, NewMember{DisplayName: "A", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	b, _ := st.CreateMember(ctx, NewMember{DisplayName: "B", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	hb, _ := st.AddHypothesis(ctx, b.ID, "intake", NewHypothesis{Statement: "x"})
	ha, _ := st.AddHypothesis(ctx, a.ID, "feedback", NewHypothesis{Statement: "y"})
	base := NewEvidence{MemberID: a.ID, AxisKey: "intake", SourceKind: "manual", ObservedAt: day(1), Mode: "said", Grade: "G4", Quote: "q"}
	cases := []struct {
		name string
		edit func(*NewEvidence)
	}{
		{"state axis", func(e *NewEvidence) { e.AxisKey = "st_stress" }},
		{"unknown axis", func(e *NewEvidence) { e.AxisKey = "nope" }},
		{"other member's hypothesis", func(e *NewEvidence) { e.Links = []EvidenceLink{{HypothesisID: hb.ID, Stance: "support"}} }},
		{"hypothesis on another axis", func(e *NewEvidence) { e.Links = []EvidenceLink{{HypothesisID: ha.ID, Stance: "support"}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.edit(&in)
			var inv *InvalidError
			if _, err := st.AddEvidence(ctx, in); !errors.As(err, &inv) {
				t.Fatalf("want InvalidError, got %v", err)
			}
		})
	}
	missing := base
	missing.MemberID = "missing"
	if _, err := st.AddEvidence(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM evidence`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rejected evidence was stored: %d (%v)", n, err)
	}
}

func TestNewIDIsSortableULID(t *testing.T) {
	a := NewID(testNow)
	b := NewID(testNow.Add(time.Millisecond))
	if len(a) != 26 || strings.Trim(a, crockford) != "" || a >= b {
		t.Fatalf("ids %s %s", a, b)
	}
	if NewID(time.UnixMilli(0))[:10] != "0000000000" {
		t.Fatal("zero time must encode to zeros")
	}
}
