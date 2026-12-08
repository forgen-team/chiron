package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
)

func judgmentOf(t *testing.T, st *SQLiteStore, memberID, id string) HypothesisView {
	t.Helper()
	axes, err := st.MemberProfile(context.Background(), memberID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range axes {
		for _, h := range a.Hypotheses {
			if h.ID == id {
				return h
			}
		}
	}
	t.Fatalf("judgment %s not found", id)
	return HypothesisView{}
}

// 판단은 근거가 아니다: 판단만 있으면 '모름', 승인된 근거가 붙으면 등급표 그대로 오른다.
func TestJudgmentConfidenceFollowsEvidenceOnly(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	j, err := st.AddJudgment(ctx, m.ID, "blocked", NewHypothesis{Statement: "막히면 혼자 오래 붙잡는 것 같다"})
	if err != nil {
		t.Fatal(err)
	}
	link := []EvidenceLink{{HypothesisID: j.ID, Stance: "support"}}
	steps := []struct {
		name    string
		ev      *NewEvidence
		want    persona.Level
		support int
	}{
		{"judgment only", nil, persona.Unknown, 0},
		{"one said G2", &NewEvidence{Grade: "G2", Mode: "said", ObservedAt: day(10), Quote: "반나절은 혼자 본다고 함", Links: link}, persona.Low, 1},
		{"plus did G1 on another day", &NewEvidence{Grade: "G1", Mode: "did", ObservedAt: day(5), Quote: "오후 내내 혼자 디버깅했다", Links: link}, persona.Medium, 2},
		{"plus two more did", &NewEvidence{Grade: "G1", Mode: "did", ObservedAt: day(3), Quote: "질문 없이 하루를 보냈다", Links: link}, persona.Medium, 3},
		{"high", &NewEvidence{Grade: "G1", Mode: "did", ObservedAt: day(1), Quote: "다음 날 아침에야 물었다", Links: link}, persona.High, 4},
		{"contradict", &NewEvidence{Grade: "G1", Mode: "did", ObservedAt: day(0), Quote: "10분 만에 바로 물었다",
			Links: []EvidenceLink{{HypothesisID: j.ID, Stance: "contradict"}}}, persona.High, 4},
	}
	for _, s := range steps {
		if s.ev != nil {
			s.ev.MemberID, s.ev.AxisKey, s.ev.SourceKind = m.ID, "blocked", "observation"
			if _, err := st.AddEvidence(ctx, *s.ev); err != nil {
				t.Fatalf("%s: %v", s.name, err)
			}
		}
		h := judgmentOf(t, st, m.ID, j.ID)
		if h.Origin != OriginJudgment || h.SupportCount != s.support {
			t.Errorf("%s: origin %q support %d", s.name, h.Origin, h.SupportCount)
		}
		if s.name != "contradict" && h.Confidence != s.want {
			t.Errorf("%s: confidence %s, want %s", s.name, h.Confidence, s.want)
		}
		if s.name == "contradict" && h.ContraCount != 1 {
			t.Errorf("contradict not counted: %+v", h)
		}
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM evidence WHERE quote LIKE '%붙잡는 것 같다%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the judgment became evidence: %d %v", n, err)
	}
}

// 1:1 준비: 내 판단이 있는 축에 "내 판단 확인" 이유가 붙는다(근거가 중간 이상이 되면 사라짐).
func TestPrepNamesJudgmentToCheck(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	if _, err := st.AddJudgment(ctx, m.ID, "channel", NewHypothesis{Statement: "급한 건 메신저보다 직접 말하는 걸 편해한다"}); err != nil {
		t.Fatal(err)
	}
	res, err := st.ReselectPrep(ctx, m.ID, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range append(res.Prep.Questions, res.Prep.Observations...) {
		if it.AxisKey == "channel" && strings.Contains(it.Reason, "내 판단 확인: 「급한 건 메신저보다 직접 말하는 걸 편해한다」") {
			found = true
		}
	}
	if !found || res.Prep.Questions[0].AxisKey != "channel" {
		t.Fatalf("prep does not lead with the judgment check: %+v", res.Prep)
	}
}

// 요약 문서: 세 칸(알려진 것·확실하지 않은 것·모르는 것), 내 판단은 '확실하지 않은 것', 은퇴 제외,
// 상태 축은 최근 확정 체크만.
func TestSummarySplitsThreeColumns(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	known, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "intake", SourceKind: "observation", ObservedAt: day(20), Mode: "did", Grade: "G1",
		Quote: "질문 목록부터 만들었다", NewHypothesis: &NewHypothesis{Statement: "열린 일을 받으면 질문 목록부터 만든다"}, NewHypothesisStance: "support"})
	if err != nil {
		t.Fatal(err)
	}
	hid := known.Links[0].HypothesisID
	if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "intake", SourceKind: "observation", ObservedAt: day(5), Mode: "said", Grade: "G2",
		Quote: "범위부터 묻는다고 함", Links: []EvidenceLink{{HypothesisID: hid, Stance: "support"}}}); err != nil {
		t.Fatal(err)
	}
	j, err := st.AddJudgment(ctx, m.ID, "intake", NewHypothesis{Statement: "큰 일은 쪼개 달라고 할 것 같다"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := st.AddJudgment(ctx, m.ID, "feedback", NewHypothesis{Statement: "은퇴할 판단"})
	if err != nil {
		t.Fatal(err)
	}
	reason := "틀렸음"
	if _, err := st.SetHypothesisRetired(ctx, m.ID, gone.ID, true, &reason); err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO state_checks (id, member_id, axis_key, observed_at, level, basis_note, basis_mode, source_kind, created_at, excluded_at)
		VALUES ('s1', ?, 'st_energy', ?, 2, '옛 체크', 'did', 'manual', ?, NULL), ('s2', ?, 'st_energy', ?, 4, '제외된 체크', 'did', 'manual', ?, ?)`,
		m.ID, day(9), day(9), m.ID, day(2), day(2), day(1))
	sum, err := st.MemberSummary(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	ax := map[string]SummaryAxis{}
	for _, a := range sum.Axes {
		ax[a.Key] = a
	}
	in := ax["intake"]
	if len(in.Known) != 1 || in.Known[0].ID != hid || len(in.Known[0].Evidence) != 2 || in.Known[0].Origin != OriginEvidence {
		t.Fatalf("known %+v", in.Known)
	}
	if len(in.Uncertain) != 1 || in.Uncertain[0].ID != j.ID || in.Uncertain[0].Origin != OriginJudgment || in.Uncertain[0].Confidence != persona.Unknown {
		t.Fatalf("uncertain %+v", in.Uncertain)
	}
	if fb := ax["feedback"]; len(fb.Known)+len(fb.Uncertain) != 0 || len(fb.Unknown) != 1 || fb.Unknown[0] != "이 축은 아직 근거가 없어요" {
		t.Fatalf("retired judgment leaked or unknown wrong: %+v", fb)
	}
	for _, s := range sum.States {
		if s.AxisKey == "st_energy" && (s.Level == nil || *s.Level != 2 || *s.BasisNote != "옛 체크") {
			t.Fatalf("state %+v, want the latest confirmed (not excluded) check", s)
		}
	}
	for _, bad := range []string{"score", "rank"} {
		if strings.Contains(strings.ToLower(jsonString(t, sum)), `"`+bad) {
			t.Fatalf("summary has a %s field", bad)
		}
	}
	ex, err := st.ExportMember(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	origins := map[string]string{}
	for _, r := range ex.Tables["hypotheses"] {
		origins[str(r["id"])] = str(r["origin"])
	}
	if origins[j.ID] != OriginJudgment || origins[hid] != OriginEvidence {
		t.Fatalf("export origins %v", origins)
	}
}

// 보존: 슬랙 원문을 지우면 판단 점검이 옮겨 둔 인용도 비운다.
func TestRetentionClearsFindingQuotes(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	seedEveryTable(t, st, m.ID, "a")
	exec(t, st, `UPDATE slack_pulls SET started_at = ? WHERE id = 'asp'`, day(120))
	exec(t, st, `DELETE FROM evidence_candidates WHERE source_kind = 'slack'`)
	if _, err := st.SetRawNotePolicy(ctx, RawNotePurge); err != nil {
		t.Fatal(err)
	}
	var quote string
	if err := st.DB().QueryRow(`SELECT quote FROM judgment_findings WHERE id = 'ajf'`).Scan(&quote); err != nil || quote != "" {
		t.Fatalf("finding quote %q after the Slack text was purged (%v)", quote, err)
	}
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
