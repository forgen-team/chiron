package rehearse

import (
	"context"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
)

// 내 판단만 있고 근거가 없는 가설은 페르소나에 넣지 않는다(판단은 근거가 아님).
// 근거가 승인돼 붙어 확신도가 생기면 들어간다.
func TestInjectionSkipsJudgmentWithoutEvidence(t *testing.T) {
	s := seed(t)
	ctx := context.Background()
	j, err := s.st.AddJudgment(ctx, s.memberID, "feedback", store.NewHypothesis{Statement: "리뷰를 받으면 말이 줄어든다"})
	if err != nil {
		t.Fatal(err)
	}
	inj := s.injection(t)
	if strings.Contains(strings.Join(inj.Texts(), "\n"), "리뷰를 받으면 말이 줄어든다") {
		t.Fatal("a judgment without evidence went into the persona")
	}
	for _, id := range inj.Snapshot().HypothesisIDs {
		if id == j.ID {
			t.Fatal("judgment id in the persona snapshot")
		}
	}
	if _, err := s.st.AddEvidence(ctx, store.NewEvidence{MemberID: s.memberID, AxisKey: "feedback", SourceKind: "observation", ObservedAt: daysAgo(2),
		Mode: "did", Grade: "G1", Quote: "리뷰 회의에서 질문 없이 끝냈다", Links: []store.EvidenceLink{{HypothesisID: j.ID, Stance: "support"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.injection(t).Texts(), "\n"), "리뷰를 받으면 말이 줄어든다") {
		t.Fatal("a judgment backed by approved evidence is missing from the persona")
	}
}
