package store

import (
	"context"
	"errors"
	"testing"
)

// 축 카드는 "근거 없음 / 근거는 있으나 가설 없음 / 가설 있음"을 나눠 알리고,
// 계산에 들어가는 근거의 강점·주의할 점 수를 둘 다 낸다. 가설 세우기는 고른 근거를 지지로 잇는다.
func TestAxisCoverageAndHypothesisFromEvidence(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지안", 30)
	other := newMember(t, st, "도윤", 30)
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	add := func(member, axis, quote, pol string) Evidence {
		t.Helper()
		ev, err := st.AddEvidence(ctx, NewEvidence{MemberID: member, AxisKey: axis, SourceKind: "manual", ObservedAt: day, Mode: "did", Grade: "G1", Quote: quote, Polarity: pol})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	a := add(m.ID, "intake", "새 작업을 먼저 맡겠다고 손들었다", PolarityStrength)
	add(m.ID, "intake", "3일로 추정한 일이 6일 걸렸다", PolarityCaution)
	c := add(m.ID, "intake", "기획서에 성공 지표를 먼저 적었다", PolarityStrength)
	x := add(m.ID, "intake", "잘못 적은 근거", PolarityCaution)
	if _, err := st.SetEvidenceExcluded(ctx, m.ID, x.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	ch := add(m.ID, "channel", "문서로 대안을 보냈다", PolarityStrength)
	theirs := add(other.ID, "intake", "다른 사람 근거", PolarityStrength)

	card := func(key string) AxisView {
		t.Helper()
		views, err := st.MemberProfile(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.Key == key {
				return v
			}
		}
		t.Fatalf("no axis %s", key)
		return AxisView{}
	}
	in := card("intake")
	if in.Coverage != CoverageEvidenceOnly || in.EvidenceCount != 3 || in.StrengthCount != 2 || in.CautionCount != 1 {
		t.Fatalf("evidence without hypothesis: %+v", in)
	}
	if fb := card("feedback"); fb.Coverage != CoverageNone || fb.StrengthCount+fb.CautionCount != 0 {
		t.Fatalf("empty axis: %+v", fb)
	}
	gaps := SummarizeAxis(in).Unknown
	if len(gaps) == 0 || gaps[0] != "근거 3건이 있지만 아직 가설이 없어요" {
		t.Fatalf("summary gaps %v", gaps)
	}
	for _, g := range gaps {
		if g == "이 축은 아직 근거가 없어요" {
			t.Fatalf("says no evidence next to 3 evidence: %v", gaps)
		}
	}

	var inv *InvalidError
	stmt := NewHypothesis{Statement: "새 작업이 나오면 먼저 맡겠다고 한다"}
	for name, ids := range map[string][]string{
		"다른 성향": {a.ID, ch.ID}, "다른 팀원": {theirs.ID}, "제외한 근거": {x.ID}, "중복": {a.ID, a.ID}, "없는 근거": {"nope"},
	} {
		if _, err := st.AddHypothesisWithEvidence(ctx, m.ID, "intake", stmt, ids); !errors.As(err, &inv) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if card("intake").Coverage != CoverageEvidenceOnly {
		t.Fatal("a refused hypothesis was stored")
	}
	h, err := st.AddHypothesisWithEvidence(ctx, m.ID, "intake", stmt, []string{a.ID, c.ID})
	if err != nil {
		t.Fatal(err)
	}
	in = card("intake")
	if in.Coverage != CoverageHypothesis || len(in.Hypotheses) != 1 || in.Hypotheses[0].ID != h.ID || in.Hypotheses[0].SupportCount != 2 {
		t.Fatalf("hypothesis from evidence: %+v", in)
	}
	if in.Confidence == "unknown" {
		t.Fatalf("linked evidence did not count: %+v", in.Hypotheses[0])
	}
}
