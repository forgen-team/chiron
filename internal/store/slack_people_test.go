package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// 슬랙 사용자 목록(014): 회차 단위 교체, 추천은 횟수 합 많은 순·이미 팀원 제외,
// 팀원 삭제는 그 사람의 목록 행·횟수까지 지우고, 내보내기에는 두 표가 없다.
func TestSlackPeopleStore(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	people := []SlackPerson{{ID: "U0JIEUN01", Name: "고은비", Title: "디자이너"}, {ID: "U0MINSU01", Name: "김민수"}, {ID: "U0HANA001", Name: "박하나"}}
	if err := st.SaveSlackPeople(ctx, "r1", people, true); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSlackMentions(ctx, "2026-08-28", "2026-11-26", []SlackMention{
		{User: "U0JIEUN01", Direction: MentionOut, Times: 2}, {User: "U0JIEUN01", Direction: MentionIn, Times: 2},
		{User: "U0MINSU01", Direction: MentionIn, Times: 4}, {User: "U0HANA001", Direction: MentionOut, Times: 1},
		{User: "U0NOTDIR1", Direction: MentionOut, Times: 50}, // 목록에 없는 사람은 추천에 안 나온다
	}); err != nil {
		t.Fatal(err)
	}
	sug, err := st.SuggestedSlackPeople(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, s := range sug {
		got = append(got, s.Name)
	}
	// 동점(4)은 이름순: 고은비(2+2) · 김민수(4), 그다음 박하나(1)
	if strings.Join(got, ",") != "고은비,김민수,박하나" || sug[0].MentionedByMe != 2 || sug[0].MentionedMe != 2 || sug[1].MentionedMe != 4 {
		t.Fatalf("suggested %+v", sug)
	}
	if again, _ := st.SuggestedSlackPeople(ctx, 1); len(again) != 1 {
		t.Fatalf("limit: %+v", again)
	}
	// 횟수를 다시 올리면 통째로 바뀐다.
	if err := st.ReplaceSlackMentions(ctx, "2026-08-29", "2026-11-27", []SlackMention{{User: "U0HANA001", Direction: MentionIn, Times: 1}}); err != nil {
		t.Fatal(err)
	}
	if sug, _ = st.SuggestedSlackPeople(ctx, 10); len(sug) != 1 || sug[0].ID != "U0HANA001" {
		t.Fatalf("after replace %+v", sug)
	}
	if err := st.ReplaceSlackMentions(ctx, "2026-08-29", "2026-11-27", []SlackMention{{User: "U0JIEUN01", Direction: MentionOut, Times: 3}}); err != nil {
		t.Fatal(err)
	}

	m, err := st.CreateMember(ctx, NewMember{DisplayName: "고은비", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	slack := " U0JIEUN01 "
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{SlackName: &slack}); err != nil {
		t.Fatal(err)
	}
	if sug, _ = st.SuggestedSlackPeople(ctx, 10); len(sug) != 0 {
		t.Fatalf("a member is still suggested: %+v", sug)
	}
	found, err := st.SearchSlackPeople(ctx, "은비", 20)
	if err != nil || len(found) != 1 || found[0].MemberID == nil || *found[0].MemberID != m.ID {
		t.Fatalf("search %+v %v", found, err)
	}

	ex, err := st.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ex)
	if _, ok := ex.Tables["slack_people"]; ok || strings.Contains(string(b), "slack_mentions") || strings.Contains(string(b), "U0HANA001") {
		t.Fatal("the Slack directory or the counts are in the export")
	}

	if err := st.DeleteMember(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM slack_people WHERE id = 'U0JIEUN01') + (SELECT COUNT(*) FROM slack_mentions WHERE slack_user_id = 'U0JIEUN01')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the deleted member's Slack rows left: %d %v", n, err)
	}
	if c, _ := st.CountSlackPeople(ctx); c != 2 {
		t.Fatalf("other people went too: %d", c)
	}

	// 다음 회차: 조각 중간엔 그대로, 마지막 조각에서 그 회차에 없던 사람을 지운다.
	if err := st.SaveSlackPeople(ctx, "r2", []SlackPerson{{ID: "U0MINSU01", Name: "김민수"}}, false); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.CountSlackPeople(ctx); c != 2 {
		t.Fatalf("middle part: %d", c)
	}
	if err := st.SaveSlackPeople(ctx, "r2", nil, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.CountSlackPeople(ctx); c != 1 {
		t.Fatalf("last part: %d", c)
	}
	if at, err := st.SlackPeopleSyncedAt(ctx); err != nil || at == nil {
		t.Fatalf("synced at %v %v", at, err)
	}
}

// 따로 둔 스위치 "슬랙 사람 목록·호출 횟수": 팀원 글 가져오기를 켜도 꺼진 채로 시작하고,
// 끄면 받은 목록·횟수·받은 시각을 지우며 바뀜은 tuning_log 에 남는다.
func TestSlackPeopleSwitch(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SetSlackSettings(ctx, SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}, true); err != nil {
		t.Fatal(err)
	}
	if on, err := st.SlackPeopleEnabled(ctx); err != nil || on {
		t.Fatalf("on by default: %v %v", on, err)
	}
	if err := st.SetSlackPeopleEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSlackPeople(ctx, "r1", []SlackPerson{{ID: "U0MINSU01", Name: "김민수"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSlackMentions(ctx, "2026-08-28", "2026-11-26", []SlackMention{{User: "U0MINSU01", Direction: MentionIn, Times: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSlackPeopleEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	var people, mentions, logs int
	if err := st.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM slack_people), (SELECT COUNT(*) FROM slack_mentions),
		(SELECT COUNT(*) FROM tuning_log WHERE target = ?)`, TuningSlackPeople).Scan(&people, &mentions, &logs); err != nil {
		t.Fatal(err)
	}
	if at, _ := st.SlackPeopleSyncedAt(ctx); people != 0 || mentions != 0 || at != nil || logs != 2 {
		t.Fatalf("after off: people %d mentions %d synced %v logs %d", people, mentions, at, logs)
	}
	if on, _ := st.SlackPeopleEnabled(ctx); on {
		t.Fatal("still on")
	}
}
