package demo

import (
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// ---- 성장 기록 ----

// growthSpec is one member's goal for this quarter and the notes the lead wrote.
// 나머지 칸은 시드 근거(행동 강점 → 해낸 것, 주의할 점 → 어려웠던 것)가 채운다.
type growthSpec struct {
	member      string
	title, body string
	notes       []store.NewGrowthNote
}

func growthFor(lang string) []growthSpec {
	if lang == i18n.KO {
		return growthKO
	}
	return growthEN
}

var growthKO = []growthSpec{
	{member: "seoyeon", title: "디자인 리뷰를 직접 이끌기", body: "작은 화면부터 리뷰 진행을 맡겨 보고, 끝나면 1:1 에서 같이 돌아봐요.",
		notes: []store.NewGrowthNote{{Kind: store.GrowthThanks, Text: "온보딩 화면 정리로 받은 감사 2건"}}},
	{member: "minsu", title: "결제 장애 대응 런북 주인 되기", body: "타임아웃 런북을 쓰고 다음 온콜 때 팀에 소개해요.",
		notes: []store.NewGrowthNote{{Kind: store.GrowthThanks, Text: "환불 회귀를 잡아 준 감사 3건"}, {Kind: store.GrowthHard, Text: "온콜 주에 리뷰가 밀림"}}},
}

var growthEN = []growthSpec{
	{member: "seoyeon", title: "Lead design reviews herself", body: "Start with small screens; look back on each one together in the 1:1.",
		notes: []store.NewGrowthNote{{Kind: store.GrowthThanks, Text: "2 thanks for tidying the onboarding screens"}}},
	{member: "minsu", title: "Own the payment incident runbook", body: "Write the timeout runbook and walk the team through it at the next on-call.",
		notes: []store.NewGrowthNote{{Kind: store.GrowthThanks, Text: "3 thanks for catching the refund regression"}, {Kind: store.GrowthHard, Text: "Reviews slipped during on-call week"}}},
}

func (s *seeder) growth() error {
	for _, spec := range growthFor(i18n.Lang()) {
		member := s.ids[spec.member]
		if member == nil {
			return fmt.Errorf("demo: growth for unknown member %s", spec.member)
		}
		if _, err := s.st.SetGrowthGoal(s.ctx, member.id, spec.title, spec.body); err != nil {
			return fmt.Errorf("demo: growth goal %q: %w", spec.title, err)
		}
		for _, n := range spec.notes {
			if _, err := s.st.AddGrowthNote(s.ctx, member.id, n); err != nil {
				return fmt.Errorf("demo: growth note %q: %w", n.Text, err)
			}
		}
	}
	return nil
}
