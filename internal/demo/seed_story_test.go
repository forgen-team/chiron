package demo

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/store"
)

// Y6: 예시 팀은 한 이야기다. 이번 주·요즘 변화가 말하는 슬랙 글은 활동 탭과
// 1:1 준비에도 같은 글로 있고(①②), 머리 라벨이 붙은 축의 6축 카드는 '근거가
// 아직 적어요'가 아니며(③), 그래도 실제로 읽거나 모델을 부른 것은 없다(④⑤ —
// 화면은 '예시 초안'·'예시 데이터'로 부른다, web 테스트).
func TestSeedTellsOneStory(t *testing.T) {
	eachLang(t, func(t *testing.T, data dataset) {
		ctx := context.Background()
		st := seeded(t, fixedNow)
		members := membersByName(t, st)
		alex := members[nameOf(data, "minsu")]

		// ① 이번 주의 슬랙 줄(요즘 변화 '글 수')의 글이 활동 탭에 그대로 있고, 출처는 읽은 것으로 나온다.
		drift, err := st.MemberDrift(ctx, alex.ID)
		if err != nil {
			t.Fatal(err)
		}
		var posts []store.DriftPost
		for _, c := range drift.Changes {
			if c.Key == "posts" {
				posts = c.Posts
			}
		}
		if len(posts) == 0 {
			t.Fatalf("%s: no posts behind the Slack line: %+v", alex.DisplayName, drift)
		}
		act, err := st.MemberActivity(ctx, alex.ID)
		if err != nil {
			t.Fatal(err)
		}
		links := map[string]bool{}
		for _, it := range act.Items {
			if it.Source == "s" && it.URL != nil {
				links[*it.URL] = true
			}
		}
		for _, p := range posts {
			if !links[p.Permalink] {
				t.Errorf("%s: post %q of the Slack line is not in the activity tab", alex.DisplayName, p.Permalink)
			}
		}
		if !act.Sources.Slack || slices.Contains(act.Gaps, "slack_off") {
			t.Errorf("%s activity: sources %+v gaps %v — shows Slack posts but says Slack is not connected", alex.DisplayName, act.Sources, act.Gaps)
		}

		// ① 1:1 준비(열린 1:1)는 지난 1:1 이후의 그 글을 센다.
		ms, err := st.ListMeetings(ctx, alex.ID)
		if err != nil {
			t.Fatal(err)
		}
		var open *store.Meeting
		for i := range ms {
			if ms[i].Status == store.MeetingHeld {
				open = &ms[i]
			}
		}
		if open == nil {
			t.Fatal("no open 1:1 for the prep")
		}
		talk, err := st.MeetingTalk(ctx, open.ID)
		if err != nil {
			t.Fatal(err)
		}
		if talk.Filled.Slack == 0 || slices.Contains(talk.Gaps, "slack_off") {
			t.Errorf("%s prep: %d Slack messages, gaps %v", alex.DisplayName, talk.Filled.Slack, talk.Gaps)
		}

		// ② 활동 탭: 슬랙 글이 있는 사람만 슬랙을 읽은 것으로, 없는 사람은 '연결 안 됨'으로 — 서로 어긋나지 않는다.
		svc := &portrait.Service{Store: st}
		for name, m := range members {
			a, err := st.MemberActivity(ctx, m.ID)
			if err != nil {
				t.Fatal(err)
			}
			slack := slices.ContainsFunc(a.Items, func(it store.ActivityItem) bool { return it.Source == "s" })
			if slack != a.Sources.Slack || slack == slices.Contains(a.Gaps, "slack_off") {
				t.Errorf("%s activity: slack items %v, sources %+v, gaps %v", name, slack, a.Sources, a.Gaps)
			}

			// ③ 머리 라벨이 붙은 축의 6축 요약은 근거가 넉넉하다(약하면 '근거가 아직 적어요').
			v, err := svc.Get(ctx, m.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range v.Labels {
				i := slices.IndexFunc(v.Traits, func(tr portrait.TraitView) bool { return tr.AxisKey == l.AxisKey })
				if i < 0 || v.Traits[i].Basis.Weak {
					t.Errorf("%s: label %q but its %s card says little evidence (%+v)", name, l.Text, l.AxisKey, v.Traits)
				}
			}
		}

		// ④⑤ 실제로 읽거나 보낸 것은 없다: 슬랙 가져오기는 꺼져 있고, 초안은 모델 호출 없이 심었다.
		set, err := st.SlackSettings(ctx)
		if err != nil || set.Enabled {
			t.Errorf("slack import enabled = %v (%v); the example team reads nothing", set.Enabled, err)
		}
		var calls int
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_calls`).Scan(&calls); err != nil || calls != 0 {
			t.Errorf("ai calls %d %v", calls, err)
		}
	})
}

// N3: 예시 팀의 약속은 그 팀원의 지난 1:1 날에 적은 것이고(기한 지난 약속도 기한보다 앞서),
// '완료 후보'인 지훈(Jordan)의 PR 은 지난 4주 열지도의 그 사람 줄에 GitHub 칸으로 보인다 —
// 데모를 무슨 요일에 띄워도.
func TestSeedPromisesWrittenAtTheirOneOnOneAndThePRShows(t *testing.T) {
	eachLang(t, func(t *testing.T, data dataset) {
		ctx := context.Background()
		for d := 0; d < 7; d++ {
			now := fixedNow.AddDate(0, 0, d)
			st := seeded(t, now)
			today := now.Format(time.DateOnly)
			list, err := st.ListPromises(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range list {
				if p.MeetingID == nil {
					t.Fatalf("%s %q: not made in a 1:1", today, p.Text)
				}
				m, err := st.GetMeeting(ctx, *p.MeetingID)
				if err != nil {
					t.Fatal(err)
				}
				written := p.CreatedAt[:10]
				if m.HeldAt == nil || (*m.HeldAt)[:10] != written {
					t.Errorf("%s %q: written %s, its 1:1 was held %v", today, p.Text, written, m.HeldAt)
				}
				if written >= today || (p.DueOn != nil && written >= (*p.DueOn)[:10]) {
					t.Errorf("%s %q: written %s, due %v — written on or after the demo day or its due day", today, p.Text, written, p.DueOn)
				}
			}
			jordan := membersByName(t, st)[nameOf(data, "jihoon")]
			var pr *store.Promise
			for i := range list {
				if list[i].MemberID == jordan.ID && list[i].Link != nil && strings.HasSuffix(list[i].Link.Key, demoFirstPR) {
					pr = &list[i]
				}
			}
			if pr == nil || pr.State != store.PromiseStateCandidate {
				t.Fatalf("%s: Jordan's PR promise %+v is not 'looks done'", today, pr)
			}
			v, err := st.Week(ctx)
			if err != nil {
				t.Fatal(err)
			}
			github := 0
			for _, r := range v.Heat.Rows {
				if r.MemberID != jordan.ID {
					continue
				}
				for i, c := range r.Cells {
					if v.Heat.Days[i] <= today {
						github += c.GitHub
					}
				}
			}
			if github == 0 {
				t.Errorf("%s (%s): Jordan's merged PR is not in the last 4 weeks", today, now.Weekday())
			}
		}
	})
}
