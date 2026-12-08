package rehearse

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
)

// 연습 상대에 주의할 점이 들어가 "쉬운 상대"만 되지 않게.
// 승인된 주의할 점 근거로 세운 가설은 polarity "caution" 으로 주입되고, 갈래 수가 4개로 늘며,
// 갈래·연습 프롬프트가 주의할 점 갈래를 빼지 말라고 지시한다.
func TestInjectionCarriesCaution(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, err := st.CreateMember(ctx, store.NewMember{DisplayName: "김지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.NewEvidence{
		{Quote: "마감 이틀 전까지 진행 상황을 공유하지 않았다", Polarity: store.PolarityCaution,
			NewHypothesis: &store.NewHypothesis{Statement: "마감이 가까울 때 진행 상황 공유를 미룬다"}},
		{Quote: "리뷰 요청에 당일 답했다",
			NewHypothesis: &store.NewHypothesis{Statement: "리뷰 요청을 받으면 그날 답한다"}},
	} {
		e.MemberID, e.AxisKey, e.SourceKind, e.ObservedAt, e.Mode, e.Grade, e.NewHypothesisStance = m.ID, "blocked", "manual", daysAgo(3), "did", "G1", "support"
		if _, err := st.AddEvidence(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	axes, err := st.MemberProfile(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range axes {
		for _, h := range a.Hypotheses {
			got[h.Statement] = h.Polarity
		}
	}
	if got["마감이 가까울 때 진행 상황 공유를 미룬다"] != store.PolarityCaution || got["리뷰 요청을 받으면 그날 답한다"] != store.PolarityStrength {
		t.Fatalf("hypothesis polarity = %v (새 가설은 근거의 구분을 따른다)", got)
	}
	inj := BuildInjection(axes, nil)
	if !inj.HasCaution() {
		t.Fatalf("caution hypothesis not injected: %+v", inj.Known)
	}
	// 강점만 있고 모두 '중간' 이상이어도 주의할 점이 있으면 갈래 4개.
	strong := Injection{Known: []KnownAxis{{Key: "blocked", Level: persona.High, Hypotheses: []KnownHypothesis{{ID: "h", Polarity: store.PolarityStrength}}}}}
	if strong.WantBranches() != MinBranches {
		t.Fatalf("strength-only branches = %d", strong.WantBranches())
	}
	strong.Known[0].Hypotheses[0].Polarity = store.PolarityCaution
	if strong.WantBranches() != MaxBranches {
		t.Fatalf("caution branches = %d, want %d", strong.WantBranches(), MaxBranches)
	}

	sys, user, err := branchesPrompt("⟦P1⟧", inj, append([]string{"마감 일정 조정 이야기"}, inj.Texts()...))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sys, "주의할 점") || !strings.Contains(sys, "쉬운 상대만 연기하지 않는다") || !strings.Contains(sys, "최소 1개") {
		t.Fatalf("branches system prompt lacks the caution rule:\n%s", sys)
	}
	body := user[strings.Index(user, "{"):]
	var in branchesInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	cautions := 0
	for _, a := range in.Known {
		for _, h := range a.Hypotheses {
			if h.Polarity == store.PolarityCaution {
				cautions++
				if len(h.Quotes) == 0 || h.Quotes[0] != "마감 이틀 전까지 진행 상황을 공유하지 않았다" {
					t.Fatalf("caution hypothesis quotes = %v", h.Quotes)
				}
			}
		}
	}
	if cautions != 1 || in.BranchCount != MaxBranches {
		t.Fatalf("input cautions = %d, branch_count = %d", cautions, in.BranchCount)
	}
	psys, _, err := practicePrompt("⟦P1⟧", inj, nil, append(append([]string{"상황", "요약", "첫마디"}, inj.Texts()...), "내 말"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(psys, "주의할 점") {
		t.Fatal("practice prompt lacks the caution rule")
	}
}
