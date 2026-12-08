package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/forgen-team/chiron/internal/signals"
)

// 이번 주(⑦). testNow = 2026-11-25(수) 09:00 UTC = 서울 18:00.
// 지은: 팀원 약속 기한 지남(+ 내 약속 기한 지남), 민수: 이번 주 마친 약속(인정할 일)·오늘 1:1·후속 늦음,
// 다인: 함께한 지 60일인데 1:1 없음(신호), 하늘: 아무 이유 없음.
func weekFixture(t *testing.T) (*SQLiteStore, map[string]Member) {
	t.Helper()
	st := migrated(t)
	ctx := context.Background()
	m := map[string]Member{"지은": newMember(t, st, "지은", 10), "민수": newMember(t, st, "민수", 10), "다인": newMember(t, st, "다인", 60), "하늘": newMember(t, st, "하늘", 5)}
	add := func(who string, in NewPromise) Promise {
		p, err := st.AddPromise(ctx, m[who].ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	add("지은", NewPromise{Owner: PromiseMember, Text: "리뷰 주기 공유", DueOn: "2026-11-20", LinkSource: LinkJira, LinkKey: "DES-88"})
	add("지은", NewPromise{Owner: PromiseLead, Text: "예산 묻기", DueOn: "2026-11-22"})
	done := add("민수", NewPromise{Owner: PromiseMember, Text: "첫 PR 머지", DueOn: "2026-11-27"})
	if _, err := st.UpdatePromise(ctx, done.ID, PromisePatch{Status: ptrTo(PromiseDone)}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyLinkStates(ctx, []LinkUpdate{{MemberID: m["지은"].ID, Source: LinkJira, Key: "DES-88", State: "wip"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMeetingRecord(ctx, m["민수"].ID, day(9), "메모"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPrepSchedule(ctx, m["민수"].ID, ptrTo(day(0))); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveActivityDay(ctx, m["지은"].ID, signals.ActivityDay{Day: "2026-11-25", Posts: 3}); err != nil {
		t.Fatal(err)
	}
	return st, m
}

func ptrTo[T any](v T) *T { return &v }

func TestWeekCareReasonsAndLater(t *testing.T) {
	st, m := weekFixture(t)
	ctx := context.Background()
	care, err := st.WeekCare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	order := []string{}
	for _, c := range care {
		got[c.MemberName] = c.Kind
		order = append(order, c.MemberName)
	}
	want := map[string]string{"지은": CarePromise, "다인": CareMeeting, "민수": CareKudo}
	if len(got) != len(want) {
		t.Fatalf("care %v, want %v", got, want)
	}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s kind %q, want %q", name, got[name], kind)
		}
	}
	// 이유별 무리 순서(약속 → 1:1 → 인정), 순위·점수 없음.
	if order[0] != "지은" || order[1] != "다인" || order[2] != "민수" {
		t.Errorf("order %v", order)
	}
	if r := care[0].Reasons[0]; r.Promise == nil || r.Promise.Text != "리뷰 주기 공유" || r.Source != LinkJira {
		t.Errorf("promise reason %+v", r)
	}
	if r := care[1].Reasons[0]; r.Rule != string(signals.RuleNoMeeting) || r.Title == "" || len(r.Basis) == 0 {
		t.Errorf("signal reason %+v", r)
	}

	if err := st.SetCareLater(ctx, m["지은"].ID, true); err != nil {
		t.Fatal(err)
	}
	if care, _ = st.WeekCare(ctx); len(care) != 2 || care[0].MemberName == "지은" {
		t.Fatalf("after later: %+v", care)
	}
	if err := st.SetCareLater(ctx, m["지은"].ID, false); err != nil {
		t.Fatal(err)
	}
	if care, _ = st.WeekCare(ctx); len(care) != 3 {
		t.Fatalf("after undo: %d", len(care))
	}
	if err := st.SetCareLater(ctx, "nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}
}

func TestWeekViewParts(t *testing.T) {
	st, m := weekFixture(t)
	v, err := st.Week(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v.Today != "2026-11-25" || len(v.Care) != 3 || v.Overdue != 2 {
		t.Fatalf("head today=%s care=%d overdue=%d", v.Today, len(v.Care), v.Overdue)
	}
	if len(v.Mine) != 1 || v.Mine[0].Text != "예산 묻기" {
		t.Errorf("mine %+v", v.Mine)
	}
	if len(v.Tracked) != 1 || v.Tracked[0].Link.Key != "DES-88" {
		t.Errorf("tracked %+v", v.Tracked)
	}
	if len(v.OneOnOnes) != 1 || v.OneOnOnes[0].MemberID != m["민수"].ID || v.OneOnOnes[0].Held || v.OneOnOnes[0].MeetingID == "" {
		t.Errorf("1:1s %+v", v.OneOnOnes)
	}
	flow := map[string][4]string{}
	for _, r := range v.Team {
		flow[r.MemberName] = r.Flow
	}
	if f := flow["민수"]; f != [4]string{FlowDone, FlowDone, FlowLate, ""} {
		t.Errorf("민수 flow %v (마친 지 9일, 후속 안 함)", f)
	}
	if f := flow["다인"]; f != [4]string{FlowNow, "", "", ""} {
		t.Errorf("다인 flow %v", f)
	}
	// 1:1 화면(/oos): 다음 1:1 의 면담 id·준비 수는 오늘 1:1 줄과 같고, 마지막 1:1 id 는 마친 1:1 이 있을 때만
	for _, r := range v.Team {
		if r.MemberID != m["민수"].ID {
			continue
		}
		o := v.OneOnOnes[0]
		if r.NextMeetingID == nil || *r.NextMeetingID != o.MeetingID || r.NextTopics != o.Topics || r.NextLearn != o.Learn {
			t.Errorf("민수 next 1:1 %+v vs today %+v", r, o)
		}
		if r.LastMeetingID == nil || *r.LastMeetingID == o.MeetingID {
			t.Errorf("민수 last 1:1 id %v", r.LastMeetingID)
		}
	}
	if len(v.Team) != 4 || v.Team[0].MemberName != "다인" {
		t.Errorf("team in name order: %+v", v.Team)
	}
	if v.Confirm == nil {
		t.Error("confirm must be an empty list, not null")
	}
}

func TestWeekHeat(t *testing.T) {
	st, m := weekFixture(t)
	v, err := st.Week(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h := v.Heat
	if len(h.Days) != 20 || h.Days[0] != "2026-11-02" || h.Days[19] != "2026-11-27" {
		t.Fatalf("days %v", h.Days)
	}
	idx := func(d string) int {
		for i, x := range h.Days {
			if x == d {
				return i
			}
		}
		t.Fatalf("no day %s", d)
		return -1
	}
	row := func(id string) WeekHeatRow {
		for _, r := range h.Rows {
			if r.MemberID == id {
				return r
			}
		}
		t.Fatalf("no row %s", id)
		return WeekHeatRow{}
	}
	ji := row(m["지은"].ID)
	if c := ji.Cells[idx("2026-11-25")]; c.Slack != 3 {
		t.Errorf("slack cell %+v", c)
	}
	if c := ji.Cells[idx("2026-11-20")]; !c.Missed || c.Due {
		t.Errorf("missed promise cell %+v", c)
	}
	if c := ji.Cells[idx("2026-11-13")]; !c.Before {
		t.Errorf("before start cell %+v (함께한 지 10일)", c)
	}
	ms := row(m["민수"].ID)
	if c := ms.Cells[idx("2026-11-16")]; !c.OneOnOne {
		t.Errorf("1:1 cell %+v", c)
	}
	if c := ms.Cells[idx("2026-11-27")]; !c.Due || c.Missed {
		t.Errorf("due cell %+v (일찍 마친 약속)", c)
	}
}

// 요즘 변화에서 '더 지켜볼 것'으로 접힌 판단(근거 글 2개 이하)은 이번 주 챙길 이유도 아니다.
// 남는 이유가 없으면 챙길 사람에서 빠진다. 22시 이후 사흘처럼 근거가 넉넉하면 이유로 남는다.
func TestWeekCareSkipsWeakDrift(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	weekend := newMember(t, st, "지은", 30)
	night := newMember(t, st, "민수", 30)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, weekend.ID, day(1))
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('q', 'r', ?, 'manual', 30, ?)`, night.ID, day(1))
	addSlack(t, st, weekend.ID, "p", "w1", "1.0", "https://x.slack.com/archives/C1/p1", strp("주말 글"), seoulAt("2026-11-22", 14, 0))
	for i, d := range []string{"2026-11-20", "2026-11-23", "2026-11-24"} {
		addSlack(t, st, night.ID, "q", fmt.Sprintf("n%d", i), fmt.Sprintf("2.%d", i), "https://x.slack.com/archives/C1/q"+fmt.Sprint(i), strp("밤 글"), seoulAt(d, 23, 0))
	}
	dr, err := st.MemberDrift(ctx, weekend.ID)
	if err != nil || len(dr.Changes) != 1 || !dr.Changes[0].Basis.Weak {
		t.Fatalf("weekend drift must be weak: %+v %v", dr, err)
	}
	care, err := st.WeekCare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	open, err := st.OpenSignals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opened := map[string]bool{}
	for _, sv := range open {
		opened[sv.MemberID+"/"+sv.Rule] = true
	}
	if !opened[weekend.ID+"/"+string(signals.RuleWeekend)] || !opened[night.ID+"/"+string(signals.RuleLateNight)] {
		t.Fatalf("signals not opened: %v", opened)
	}
	if len(care) != 1 || care[0].MemberID != night.ID || care[0].Reasons[0].Rule != string(signals.RuleLateNight) {
		t.Fatalf("care %+v", care)
	}
}
