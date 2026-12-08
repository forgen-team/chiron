package demo

import (
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/store"
)

// ---- 성향 표현 ----

// portraitSpec is one member's example portrait. 대하는 법 and the line come
// from the rule-based draft (the member's hypotheses and their evidence);
// labels, feedback and push are written here as a model would (the 예시 모드
// sends nothing). Each part cites evidence of the axis it names.
type portraitSpec struct {
	member      string
	labels      [][2]string // axis, text
	fbAxis      string
	where, how  string
	medium      string
	note        string
	pushAxis    string
	title, body string
}

func portraitsFor(lang string) []portraitSpec {
	if lang == i18n.KO {
		return portraitsKO
	}
	return portraitsEN
}

var portraitsKO = []portraitSpec{
	{member: "minsu", labels: [][2]string{{"intake", "열린 범위는 혼자 먼저 정리"}, {"blocked", "막히면 반나절 혼자 붙잡음"}, {"feedback", "리뷰는 글로 받아 정리"}},
		fbAxis: "feedback", where: portrait.WherePrivate, how: portrait.HowQuestion, medium: portrait.MediumWritten, note: "리뷰 코멘트처럼 글로 먼저 주면 정리해서 답한다",
		pushAxis: "intake", title: "설계 문서부터 맡기기", body: "범위가 열린 일은 설계 문서를 먼저 쓰고 리뷰받는 순서로 맡긴다"},
	{member: "seoyeon", labels: [][2]string{{"blocked", "막힘은 반나절 안에 공유"}, {"feedback", "지적엔 이유를 먼저 설명"}},
		fbAxis: "feedback", where: portrait.WherePrivate, how: portrait.HowDirect, medium: portrait.MediumSpoken, note: "받은 지적은 다음 날 정리해 오니 하루 여유를 둔다",
		pushAxis: "motivation_drivers", title: "팀이 함께 쓰는 화면 맡기기", body: "만든 결과가 바로 쓰이는 공용 컴포넌트를 맡긴다"},
	{member: "jihoon", labels: [][2]string{{"motivation_drivers", "같은 작업이 이어지면 지루하다고 말함"}, {"channel", "퇴근 뒤 요청은 다음 날 답함"}},
		fbAxis: "motivation_drivers", where: portrait.WherePrivate, how: portrait.HowQuestion, medium: portrait.MediumSpoken, note: "인터뷰가 시안에 반영된 이야기부터 꺼낸다",
		pushAxis: "motivation_drivers", title: "사용자 인터뷰 맡기기", body: "인터뷰에서 나온 말을 시안으로 잇는 일을 맡긴다"},
	{member: "yuna", labels: [][2]string{{"intake", "새 가이드엔 예시부터 요청"}, {"channel", "급하면 슬랙에서 바로 답함"}},
		fbAxis: "intake", where: portrait.WherePrivate, how: portrait.HowDirect, medium: portrait.MediumWritten, note: "예시 답변을 함께 주면 바로 적용한다",
		pushAxis: "intake", title: "응대 예시 모음 만들기", body: "새 가이드마다 예시 답변을 먼저 모아 팀에 공유하게 한다"},
}

var portraitsEN = []portraitSpec{
	{member: "minsu", labels: [][2]string{{"intake", "Sorts open scope alone first"}, {"blocked", "Holds on half a day when stuck"}, {"feedback", "Takes reviews in writing"}},
		fbAxis: "feedback", where: portrait.WherePrivate, how: portrait.HowQuestion, medium: portrait.MediumWritten, note: "Written first, like review comments; answers after sorting them",
		pushAxis: "intake", title: "Lead with a design doc", body: "Give open-ended work as: write the design doc first, then get it reviewed"},
	{member: "seoyeon", labels: [][2]string{{"blocked", "Shares blockers within half a day"}, {"feedback", "Explains the why before fixing"}},
		fbAxis: "feedback", where: portrait.WherePrivate, how: portrait.HowDirect, medium: portrait.MediumSpoken, note: "Comes back the next day with a write-up — leave a day",
		pushAxis: "motivation_drivers", title: "Own a shared screen", body: "Give shared components the whole team uses right away"},
	{member: "jihoon", labels: [][2]string{{"motivation_drivers", "Says repeat work gets dull"}, {"channel", "Answers after-hours asks next day"}},
		fbAxis: "motivation_drivers", where: portrait.WherePrivate, how: portrait.HowQuestion, medium: portrait.MediumSpoken, note: "Open with how interviews made it into the design",
		pushAxis: "motivation_drivers", title: "Run user interviews", body: "Give the work of turning interview quotes into designs"},
	{member: "yuna", labels: [][2]string{{"intake", "Asks for examples on new guides"}, {"channel", "Answers right away in Slack"}},
		fbAxis: "intake", where: portrait.WherePrivate, how: portrait.HowDirect, medium: portrait.MediumWritten, note: "Applies it right away when examples come with it",
		pushAxis: "intake", title: "Build a reply example set", body: "Have them gather example replies for each new guide and share them"},
}

func (s *seeder) portraits() error {
	for _, spec := range portraitsFor(i18n.Lang()) {
		member := s.ids[spec.member]
		if member == nil {
			return fmt.Errorf("demo: portrait for unknown member %s", spec.member)
		}
		axes, err := s.st.MemberProfile(s.ctx, member.id)
		if err != nil {
			return fmt.Errorf("demo: profile %s: %w", spec.member, err)
		}
		sensitive, err := s.st.SensitiveEvidenceIDs(s.ctx, member.id)
		if err != nil {
			return fmt.Errorf("demo: sensitive %s: %w", spec.member, err)
		}
		cites := axisEvidence(axes, sensitive)
		d := portrait.Rules(axes, sensitive)
		traitEvidence := map[string]int{}
		if d.Traits != nil {
			for _, tr := range *d.Traits {
				traitEvidence[tr.AxisKey] = len(tr.EvidenceIDs)
			}
		}
		labels := []store.PortraitItem{}
		for _, l := range spec.labels {
			// 머리 라벨과 같은 축의 6축 카드가 '근거가 아직 적어요'면 서로 어긋난다(Y6 ③).
			if traitEvidence[l[0]] <= store.WeakBasisMax {
				return fmt.Errorf("demo: label %q of %s rests on %d evidence on %s (more than %d needed)", l[1], spec.member, traitEvidence[l[0]], l[0], store.WeakBasisMax)
			}
			labels = append(labels, store.PortraitItem{AxisKey: l[0], Text: l[1], EvidenceIDs: cites[l[0]]})
		}
		d.Items[store.PortraitLabel] = labels
		d.Feedback = &store.PortraitFeedback{Where: spec.where, How: spec.how, Medium: spec.medium, Note: spec.note, EvidenceIDs: cites[spec.fbAxis]}
		d.Push = &store.PortraitPush{Title: spec.title, Body: spec.body, EvidenceIDs: cites[spec.pushAxis]}
		rec, err := s.st.GetPortrait(s.ctx, member.id)
		if err != nil {
			return err
		}
		rec = portrait.ApplyDraft(rec, d, s.clock().Format(store.TimeLayout), portrait.SourceAI)
		if err := s.st.SavePortrait(s.ctx, rec); err != nil {
			return fmt.Errorf("demo: portrait %s: %w", spec.member, err)
		}
	}
	return nil
}

// axisEvidence is up to three usable evidence ids per axis.
func axisEvidence(axes []store.AxisView, sensitive map[string]bool) map[string][]string {
	out := map[string][]string{}
	for _, a := range axes {
		for i := len(a.Evidence) - 1; i >= 0; i-- {
			e := a.Evidence[i]
			if e.ExcludedAt != nil || sensitive[e.ID] || e.ExplanationPendingCheck() || len(out[a.Key]) >= 3 {
				continue
			}
			out[a.Key] = append(out[a.Key], e.ID)
		}
	}
	return out
}
