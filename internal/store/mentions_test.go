package store

import (
	"context"
	"testing"
)

// 슬랙 원문의 사람 부르기(<@U…>)는 화면·판단에 날것으로 나가지 않는다: 팀원은 팀원 이름, 슬랙 사용자
// 목록에 있는 사람은 표시명(없으면 이름), 목록에 없으면 슬랙이 붙여 보낸 이름, 그것도 없으면 @사람(그룹은 @그룹).
func TestSlackMentionsShowAsNames(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 90)
	exec(t, st, `UPDATE members SET slack_name = 'U0MEMBER01' WHERE id = ?`, m.ID)
	people := []SlackPerson{{ID: "U0GARAM01", Name: "김가람", DisplayName: "가람"}, {ID: "U0HANUL01", Name: "박하늘"}}
	if err := st.SaveSlackPeople(ctx, "people-1", people, true); err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, m.ID, day(1))
	raw := "<@U0GARAM01> 확인 부탁해요, <@U0HANUL01> 님도요. <@U0MEMBER01> <@U0OTHER01|민수> <@U0NOBODY1> <@S0TEAM001> 끝"
	want := "@가람 확인 부탁해요, @박하늘 님도요. @지은 @민수 @사람 @그룹 끝"
	addSlack(t, st, m.ID, "p", "s1", "1764000000.000100", "https://x.slack.com/archives/C1/p1764000000000100", strp(raw), formatTime(st.now().AddDate(0, 0, -1)))
	addSlack(t, st, m.ID, "p", "s2", "1764000001.000100", "https://x.slack.com/archives/C1/p1764000001000100", nil, formatTime(st.now().AddDate(0, 0, -1)))

	// 뽑기·승인이 읽는 글(인용 대조도 같은 글로 한다).
	msgs, err := st.SlackPullMessages(ctx, "p")
	if err != nil || len(msgs) != 2 {
		t.Fatalf("pull messages %+v %v", msgs, err)
	}
	if msgs[0].Text == nil || *msgs[0].Text != want || msgs[1].Text != nil {
		t.Fatalf("pull message text %v / %v", textOr(msgs[0].Text), msgs[1].Text)
	}
	// 팀원 활동 타임라인.
	view, err := st.MemberActivity(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range view.Items {
		if it.Title != nil && *it.Title == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("timeline items %+v", view.Items)
	}
	// 판단 점검에 보내는 글.
	texts, err := memberSlackTexts(ctx, st.db, m.ID, st.now().AddDate(0, 0, -7), 10)
	if err != nil || len(texts) != 1 || *texts[0].Text != want {
		t.Fatalf("judge texts %+v %v", texts, err)
	}
	// 저장된 원문은 그대로(다시 계산·내보내기는 원문 기준).
	var stored string
	if err := st.DB().QueryRow(`SELECT text FROM slack_messages WHERE id = 's1'`).Scan(&stored); err != nil || stored != raw {
		t.Fatalf("stored text changed: %q %v", stored, err)
	}
}

func textOr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// 원문을 펼쳐 읽으니 슬랙 표기도 읽히는 모양으로: 링크는 이름(이름이 없으면 주소), 채널은 #이름
// (가져온 글의 채널 이름, 없으면 #채널), 알림은 @channel·@here, 그룹은 @이름, &lt; &gt; &amp; 는 글자로.
func TestSlackMarkupReadsAsText(t *testing.T) {
	names := map[string]string{"C0DEV0001": "dev", "U0GARAM01": "가람"}
	cases := map[string]string{
		"<https://example.test/doc|설계 문서> 봐 주세요":         "설계 문서 봐 주세요",
		"주소 <https://example.test/a?b=1&amp;c=2> 참고":     "주소 https://example.test/a?b=1&c=2 참고",
		"<#C0DEV0001> 와 <#C0OPS0001|ops> 와 <#C0NONE001>": "#dev 와 #ops 와 #채널",
		"<!channel> <!here|here> <!everyone> 공지":         "@channel @here @everyone 공지",
		"<!subteam^S0TEAM001|@backend> <!subteam^S0X01>": "@backend @그룹",
		"<!date^1764000000^{date}|12월 1일> 배포":            "12월 1일 배포",
		"<@U0GARAM01> a &lt; b &gt; c":                   "@가람 a < b > c",
		"그냥 글":                                           "그냥 글",
	}
	for raw, want := range cases {
		if got := renderMentions(raw, names); got != want {
			t.Errorf("%q → %q, want %q", raw, got, want)
		}
	}
}
