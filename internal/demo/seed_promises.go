package demo

import (
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// ---- 약속 ----

// promiseSpec is one example promise: made in the member's 1:1 `in` (a meeting
// label of the dataset — written that day, before it is due), due n days from
// today (0 = no date), an optional Jira key / PR, and the state the collector
// last saw for it.
type promiseSpec struct {
	member, owner string
	in            string
	text          string
	due           int
	link, seen    string
	done          bool // 이미 마친 약속(이번 주 '인정할 일')
}

func promisesFor(lang string) []promiseSpec {
	if lang == i18n.KO {
		return promisesKO
	}
	return promisesEN
}

// N3: 약속은 그 팀원의 지난 1:1(in)에서 그날 적은 것 — 기한 지난 약속도 기한보다 앞서 적었다.
// 네 무리가 다 보이게: 완료 후보(머지됨) · 기한 지남 · 진행 중(할 일 → 진행 중) · 링크 없음 · 끝남(이번 주 '인정할 일').
var promisesKO = []promiseSpec{
	{member: "seoyeon", owner: store.PromiseMember, in: "s3", text: "디자인 리뷰 주기 팀에 공유", due: -5, link: "DES-88"},
	{member: "seoyeon", owner: store.PromiseLead, in: "s4", text: "PM 에게 리서치 예산 묻기", due: 3},
	{member: "minsu", owner: store.PromiseMember, in: "k4", text: "타임아웃 런북 쓰기", due: 2, link: "PAY-415", seen: "wip"},
	{member: "minsu", owner: store.PromiseLead, in: "k4", text: "큐 이전 페어링 상대 찾기", due: -6},
	{member: "jihoon", owner: store.PromiseMember, in: "p3", text: "첫 PR 머지하기", due: -1, link: demoFirstPR, seen: "merged"},
	{member: "yuna", owner: store.PromiseMember, in: "c3", text: "회귀 체크리스트 v2", due: 5, link: "QA-210", seen: "review"},
	{member: "yuna", owner: store.PromiseMember, in: "c3", text: "릴리스 전 회귀 목록 공유", due: 1, done: true},
}

var promisesEN = []promiseSpec{
	{member: "seoyeon", owner: store.PromiseMember, in: "s3", text: "Share the design review cadence with the team", due: -5, link: "DES-88"},
	{member: "seoyeon", owner: store.PromiseLead, in: "s4", text: "Ask PM about the research budget", due: 3},
	{member: "minsu", owner: store.PromiseMember, in: "k4", text: "Write the timeout runbook", due: 2, link: "PAY-415", seen: "wip"},
	{member: "minsu", owner: store.PromiseLead, in: "k4", text: "Find a pairing partner for the queue migration", due: -6},
	{member: "jihoon", owner: store.PromiseMember, in: "p3", text: "Get the first PR merged", due: -1, link: demoFirstPR, seen: "merged"},
	{member: "yuna", owner: store.PromiseMember, in: "c3", text: "Regression checklist v2", due: 5, link: "QA-210", seen: "review"},
	{member: "yuna", owner: store.PromiseMember, in: "c3", text: "Share the regression list before the release", due: 1, done: true},
}

// heldMeeting is the id and held day of the member's 1:1 with the label.
func (s *seeder) heldMeeting(member, label string) (string, time.Time, bool) {
	id := s.ids[member].meetings[label]
	for _, m := range append(append([]meetingSpec{}, s.data.past...), s.data.open...) {
		if id != "" && m.member == member && m.label == label {
			held, err := time.Parse(store.TimeLayout, s.day(-m.daysAgo))
			return id, held, err == nil
		}
	}
	return "", time.Time{}, false
}

func (s *seeder) promises() error {
	var seen []store.LinkUpdate
	for _, spec := range promisesFor(i18n.Lang()) {
		member := s.ids[spec.member]
		if member == nil {
			return fmt.Errorf("demo: promise for unknown member %s", spec.member)
		}
		meetingID, held, ok := s.heldMeeting(spec.member, spec.in)
		if !ok {
			return fmt.Errorf("demo: promise %q from unknown 1:1 %s/%s", spec.text, spec.member, spec.in)
		}
		in := store.NewPromise{Owner: spec.owner, Text: spec.text, MeetingID: meetingID}
		if spec.due != 0 {
			in.DueOn = s.day(spec.due)[:10]
		}
		if spec.link != "" {
			in.LinkKey, in.LinkSource = spec.link, store.LinkJira
			if spec.link[0] == '#' {
				in.LinkSource = store.LinkGitHub
			}
		}
		// 적은 때(created_at)는 그 1:1 날 — 시계를 잠깐 그날로 돌려 store API 로 적는다.
		s.st.SetClock(func() time.Time { return held.Add(10*time.Hour + s.clock().Sub(s.now)) })
		p, err := s.st.AddPromise(s.ctx, member.id, in)
		s.st.SetClock(s.clock)
		if err != nil {
			return fmt.Errorf("demo: promise %q: %w", spec.text, err)
		}
		// 링크는 저장된 키로 따라간다(PR 은 그 팀원의 저장소가 붙은 'example-team/web#2238').
		if p.Link != nil && spec.seen != "" {
			seen = append(seen, store.LinkUpdate{MemberID: member.id, Source: in.LinkSource, Key: p.Link.Key, State: spec.seen})
		}
		if spec.done {
			if _, err := s.st.UpdatePromise(s.ctx, p.ID, store.PromisePatch{Status: ptr(store.PromiseDone)}); err != nil {
				return fmt.Errorf("demo: finish promise %q: %w", spec.text, err)
			}
		}
	}
	_, err := s.st.ApplyLinkStates(s.ctx, seen)
	return err
}
