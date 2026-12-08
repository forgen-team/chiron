package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// 1:1 (025): 준비 중인 1:1 을 열면 이야기할 것을 활동에서 채우고(빼면 다시 채우지 않음),
// 마치면 체크하지 않은 적은 줄만 다음 1:1 로 넘어간다. 나만 보는 메모는 면담 기록(raw_note)에 섞이지 않는다.
func TestMeetingTalkFillCarryAndPrivate(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setActivity(t, st)
	gh := "jlee"
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, GitHubLogin: &gh})
	jira := "5b10ac8d82e05b22cc7d4ef5"
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{JiraAccount: &jira}); err != nil {
		t.Fatal(err)
	}
	for _, up := range []ActivityUpload{
		{MemberID: m.ID, Source: "g", Events: []ActivityIncoming{
			{ExtID: "acme-pay/api#5:review_requested", Kind: "review_requested", Key: "#5", Title: "오래 기다린 리뷰", State: "open", Place: "acme-pay/api", At: "2026-11-21T01:00:00Z"},
			{ExtID: "acme-pay/api#6:review_requested", Kind: "review_requested", Key: "#6", Title: "방금 온 리뷰", State: "open", Place: "acme-pay/api", At: "2026-11-25T01:00:00Z"},
			{ExtID: "acme-pay/api#7:pr_merged", Kind: "pr_merged", Key: "#7", Title: "머지한 PR", State: "merged", Place: "acme-pay/api", At: "2026-11-22T01:00:00Z"}}},
		{MemberID: m.ID, Source: "j", Events: []ActivityIncoming{
			{ExtID: "PAY-4:status:a", Kind: "status", Key: "PAY-4", Title: "결제 시간 초과", State: "진행 중", Place: "PAY", At: "2026-11-23T01:00:00Z"}}},
	} {
		if _, err := st.ReceiveActivity(ctx, up); err != nil {
			t.Fatal(err)
		}
	}
	day := "2026-11-26T00:00:00.000Z"
	prep, err := st.SetPrepSchedule(ctx, m.ID, &day)
	if err != nil {
		t.Fatal(err)
	}
	mid := prep.Prep.MeetingID
	talk, err := st.MeetingTalk(ctx, mid)
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, tp := range talk.Topics {
		kinds = append(kinds, tp.Kind+":"+*tp.Ref)
	}
	if strings.Join(kinds, ",") != "review_waiting:#5,jira_moved:PAY-4" || talk.Filled.GitHub != 3 || talk.Filled.Jira != 1 || len(talk.SinceItems) != 2 || talk.Since != nil {
		t.Fatalf("filled %v %+v %+v", kinds, talk.Filled, talk.SinceItems)
	}
	if err := st.SetTopicRemoved(ctx, mid, talk.Topics[0].ID, true); err != nil {
		t.Fatal(err)
	}
	mine, err := st.AddMeetingTopic(ctx, mid, TopicMember, "  이직 고민\n이야기  ")
	if err != nil || mine.Text != "이직 고민 이야기" || mine.Source != "m" {
		t.Fatalf("member topic %+v %v", mine, err)
	}
	done, _ := st.AddMeetingTopic(ctx, mid, TopicTalk, "다룬 주제")
	if _, err := st.AddMeetingTopic(ctx, mid, "other", "x"); err == nil {
		t.Fatal("unknown section")
	}
	if err := st.SetAgendaCheck(ctx, mid, "topic:"+done.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAgendaCheck(ctx, mid, "drop table", true); err == nil {
		t.Fatal("bad agenda key")
	}
	if err := st.SetPrivateNote(ctx, mid, "나만 볼 메모"); err != nil {
		t.Fatal(err)
	}
	talk, _ = st.MeetingTalk(ctx, mid)
	if !talk.Topics[0].Removed || len(talk.Topics) != 4 || len(talk.Checks) != 1 || talk.PrivateNote == nil || *talk.PrivateNote != "나만 볼 메모" {
		t.Fatalf("again %+v", talk)
	}
	if got, _ := st.GetMeeting(ctx, mid); got.RawNote != nil {
		t.Fatalf("private note leaked into the record %v", *got.RawNote)
	}

	next := "2026-12-10T00:00:00.000Z"
	fin, err := st.FinishMeeting(ctx, mid, "2026-11-25T00:00:00.000Z", &next)
	if err != nil || fin.Meeting.Status != MeetingHeld || fin.Carried != 1 || fin.NextMeetingID == mid {
		t.Fatalf("finish %+v %v", fin, err)
	}
	if _, err := st.FinishMeeting(ctx, mid, "2026-11-25T00:00:00.000Z", nil); err == nil {
		t.Fatal("finished twice")
	}
	nt, _ := st.MeetingTalk(ctx, fin.NextMeetingID)
	var carried *MeetingTopic
	for i, tp := range nt.Topics {
		if tp.Kind == "note" {
			carried = &nt.Topics[i]
		}
	}
	if carried == nil || carried.Text != "이직 고민 이야기" || carried.Section != TopicMember || carried.FromMeetingID == nil || *carried.FromMeetingID != mid ||
		carried.FromDay == nil || nt.Since == nil || *nt.Since != "2026-11-25T00:00:00.000Z" {
		t.Fatalf("next 1:1 %+v since %v", nt.Topics, nt.Since)
	}
	if p, _ := st.GetPrep(ctx, m.ID); p.Prep == nil || p.Prep.ScheduledAt == nil || *p.Prep.ScheduledAt != next {
		t.Fatalf("next day %+v", p.Prep)
	}
	if err := st.SetTopicRemoved(ctx, "nope", carried.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown meeting %v", err)
	}
}
