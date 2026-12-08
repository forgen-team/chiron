package rehearse

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

var testNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func migrated(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	return st
}

func daysAgo(n int) string { return testNow.AddDate(0, 0, -n).Format(store.TimeLayout) }

// seeded: one approved hypothesis with two evidence (one later excluded), a
// pending candidate, and an approved candidate flagged as sensitive.
type seeded struct {
	st        *store.SQLiteStore
	memberID  string
	hypID     string
	excluded  string
	pending   string
	sensitive string
}

func seed(t *testing.T) seeded {
	t.Helper()
	ctx := context.Background()
	st := migrated(t)
	m, err := st.CreateMember(ctx, store.NewMember{DisplayName: "김지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	s := seeded{st: st, memberID: m.ID, excluded: "회의 중에 노트북만 보고 있었다", pending: "검토 전 후보 인용: 리뷰를 미뤘다", sensitive: "요즘 병원에 다닌다고 함"}
	ev, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: daysAgo(10),
		Mode: "did", Grade: "G1", Quote: "막히면 반나절 혼자 붙잡았다", NewHypothesis: &store.NewHypothesis{Statement: "막히면 반나절은 혼자 붙잡는다"}, NewHypothesisStance: "support"})
	if err != nil {
		t.Fatal(err)
	}
	s.hypID = ev.Links[0].HypothesisID
	link := []store.EvidenceLink{{HypothesisID: s.hypID, Stance: "support"}}
	ex, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: daysAgo(5),
		Mode: "did", Grade: "G1", Quote: s.excluded, Links: link})
	if err != nil {
		t.Fatal(err)
	}
	reason := "다른 사람과 헷갈림"
	if _, err := st.SetEvidenceExcluded(ctx, m.ID, ex.ID, true, &reason); err != nil {
		t.Fatal(err)
	}
	s.queueCandidates(t, link)
	return s
}

func (s seeded) queueCandidates(t *testing.T, link []store.EvidenceLink) {
	t.Helper()
	ctx := context.Background()
	payload := func(q string) []byte {
		b, _ := json.Marshal(map[string]any{"axisKey": "blocked", "quote": q})
		return b
	}
	err := s.st.ReplaceMeetingCandidates(ctx, s.memberID, "m1", []store.NewCandidate{
		{Payload: payload(s.pending)},
		{Payload: payload(s.sensitive), SensitiveFlags: []string{"health"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cands, err := s.st.ListMeetingCandidates(ctx, "m1")
	if err != nil || len(cands) != 2 {
		t.Fatalf("candidates %v %v", cands, err)
	}
	_, err = s.st.ApproveCandidate(ctx, cands[1].ID, store.ApproveInput{SourceID: "m1", Evidence: store.NewEvidence{
		AxisKey: "blocked", SourceKind: "meeting", ObservedAt: daysAgo(3), Mode: "said", Grade: "G2", Quote: s.sensitive, Links: link}})
	if err != nil {
		t.Fatal(err)
	}
}

func (s seeded) injection(t *testing.T) Injection {
	t.Helper()
	ctx := context.Background()
	axes, err := s.st.MemberProfile(ctx, s.memberID)
	if err != nil {
		t.Fatal(err)
	}
	sens, err := s.st.SensitiveEvidenceIDs(ctx, s.memberID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sens) != 1 {
		t.Fatalf("sensitive evidence %v, want the one approved sensitive candidate", sens)
	}
	return BuildInjection(axes, sens)
}

func TestInjectionUsesApprovedEvidenceOnly(t *testing.T) {
	s := seed(t)
	inj := s.injection(t)
	all := strings.Join(inj.Texts(), "\n")
	cases := []struct {
		name, text string
	}{
		{"pending candidate (not approved)", s.pending},
		{"approved candidate flagged sensitive", s.sensitive},
		{"excluded evidence", s.excluded},
	}
	for _, c := range cases {
		if strings.Contains(all, c.text) {
			t.Errorf("%s leaked into the persona: %q", c.name, c.text)
		}
	}
	if !strings.Contains(all, "막히면 반나절 혼자 붙잡았다") || !strings.Contains(all, "막히면 반나절은 혼자 붙잡는다") {
		t.Fatalf("approved evidence and hypothesis missing: %s", all)
	}
	snap := inj.Snapshot()
	if len(snap.HypothesisIDs) != 1 || snap.HypothesisIDs[0] != s.hypID || len(snap.EvidenceIDs) != 1 {
		t.Fatalf("snapshot %+v", snap)
	}
}

func TestInjectionListsUnknownAxes(t *testing.T) {
	inj := seed(t).injection(t)
	if len(inj.Known) != 1 || inj.Known[0].Key != "blocked" {
		t.Fatalf("known %+v", inj.Known)
	}
	unknown := map[string]string{}
	for _, u := range inj.Unknown {
		unknown[u.AxisKey] = u.Reason
	}
	for _, key := range []string{"intake", "feedback", "motivation_drivers", "stress_signs", "channel"} {
		if unknown[key] != i18n.T("screen.rehearse.no_evidence") {
			t.Errorf("axis %s: unknown reason %q", key, unknown[key])
		}
	}
	if inj.WantBranches() != MaxBranches {
		t.Fatalf("branches %d, want 4 when axes are unknown", inj.WantBranches())
	}
}

func TestInjectionSkipsUnknownConfidenceAndNamesCondition(t *testing.T) {
	cond := "리뷰어가 선배일 때"
	axes := []store.AxisView{
		{Key: "feedback", Label: "피드백 수용", Confidence: persona.Unknown, Hypotheses: []store.HypothesisView{
			{Hypothesis: store.Hypothesis{ID: "h0", Statement: "근거가 약한 가설"}, Confidence: persona.Unknown},
		}, Evidence: []store.Evidence{{ID: "e0", Quote: "약한 근거", Grade: "G4", Links: []store.EvidenceLink{{HypothesisID: "h0", Stance: "support"}}}}},
		{Key: "blocked", Label: "막혔을 때 행동", Confidence: persona.Low, Hypotheses: []store.HypothesisView{
			{Hypothesis: store.Hypothesis{ID: "h1", Statement: "묻기를 미룬다", Situation: &cond}, Confidence: persona.Low},
		}, Evidence: []store.Evidence{{ID: "e1", Quote: "선배에게는 못 물었다", Grade: "G2", Links: []store.EvidenceLink{{HypothesisID: "h1", Stance: "support"}}}}},
	}
	inj := BuildInjection(axes, nil)
	if len(inj.Known) != 1 || inj.Known[0].Key != "blocked" {
		t.Fatalf("known %+v", inj.Known)
	}
	if len(inj.Unknown) != 2 || inj.Unknown[0].AxisKey != "feedback" || !strings.Contains(inj.Unknown[1].Reason, cond) {
		t.Fatalf("unknown %+v", inj.Unknown)
	}
	round := inj.WithTexts(inj.Texts())
	if strings.Join(round.Texts(), "|") != strings.Join(inj.Texts(), "|") {
		t.Fatal("WithTexts(Texts()) changed the injection")
	}
}

// R4: 은퇴한 가설과 그 문장은 페르소나에 들어가지 않고, 되살리면 다시 들어간다.
func TestInjectionSkipsRetiredHypothesis(t *testing.T) {
	s := seed(t)
	ctx := context.Background()
	reason := "역할이 바뀜"
	if _, err := s.st.SetHypothesisRetired(ctx, s.memberID, s.hypID, true, &reason); err != nil {
		t.Fatal(err)
	}
	inj := s.injection(t)
	if all := strings.Join(inj.Texts(), "\n"); strings.Contains(all, "막히면 반나절은 혼자 붙잡는다") {
		t.Fatalf("retired hypothesis leaked into the persona: %s", all)
	}
	if snap := inj.Snapshot(); len(snap.HypothesisIDs) != 0 {
		t.Fatalf("snapshot keeps the retired hypothesis: %+v", snap)
	}
	if _, err := s.st.SetHypothesisRetired(ctx, s.memberID, s.hypID, false, nil); err != nil {
		t.Fatal(err)
	}
	if snap := s.injection(t).Snapshot(); len(snap.HypothesisIDs) != 1 {
		t.Fatalf("revived hypothesis missing: %+v", snap)
	}
}
