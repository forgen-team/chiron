package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/forgen-team/chiron/internal/signals"
)

// 판단 밑 '왜' 줄: 같은 근거는 한 번만 세고, 최근 것부터, 날짜는 서울 날짜로 한 번씩.
// 근거가 WeakBasisMax 개 이하면 약한 판단이다.
func TestNewBasisCountsDaysAndWeak(t *testing.T) {
	posts := map[string]BasisPost{
		"a": {EvidenceID: "a", At: "2026-11-19T01:00:00Z"},
		"b": {EvidenceID: "b", At: "2026-12-01T16:30:00Z"}, // 서울 12/2 01:30
		"c": {EvidenceID: "c", At: "2026-12-02T03:00:00Z"},
	}
	b := NewBasis(" 진행 전 확인을 먼저 요청한 일 ", []string{"a", "b", "c", "a", "gone"}, posts)
	if b.Why != "진행 전 확인을 먼저 요청한 일" || b.Count != 3 || b.Weak {
		t.Fatalf("basis %+v", b)
	}
	if !reflect.DeepEqual(b.Days, []string{"2026-12-02", "2026-11-19"}) || b.Posts[0].EvidenceID != "c" || b.Posts[2].EvidenceID != "a" {
		t.Fatalf("days %v posts %+v", b.Days, b.Posts)
	}
	// 6축 카드 머리의 확신도 같은 두 수로: 약하면 낮음, 서로 다른 날 5일 이상이면 높음, 그 사이는 중간.
	if b.Confidence != "medium" {
		t.Fatalf("3 evidence on 2 days: %q", b.Confidence)
	}
	spread := map[string]BasisPost{}
	var ids []string
	for i := 1; i <= SpreadDays; i++ {
		id := string(rune('a' + i))
		spread[id] = BasisPost{EvidenceID: id, At: "2026-11-0" + string(rune('0'+i)) + "T03:00:00Z"}
		ids = append(ids, id)
	}
	if h := NewBasis("x", ids, spread); h.Confidence != "high" || len(h.Days) != SpreadDays {
		t.Fatalf("spread basis %+v", h)
	}
	if w := NewBasis("x", []string{"a", "b"}, posts); !w.Weak || w.Count != 2 || w.Confidence != "low" {
		t.Fatalf("two evidence must be weak: %+v", w)
	}
	if e := NewBasis("", nil, posts); !e.Weak || e.Count != 0 || e.Days == nil || e.Posts == nil {
		t.Fatalf("empty basis %+v", e)
	}
}

// 원문 펼치기: 슬랙 근거는 인용이 든 그 가져오기의 메시지에 이어 붙여(한 번 찾으면 남겨 둔다)
// 메시지 전문·채널·링크를 보이고, 사람 부르기는 이름으로 바꾼다. 메시지를 못 찾으면 인용을 보인다.
// 뺀 근거는 원문에 나오지 않는다.
func TestBasisPostsLinkSlackMessages(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 90)
	exec(t, st, `UPDATE members SET slack_name = 'U0MEMBER01' WHERE id = ?`, m.ID)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, m.ID, day(1))
	at := seoulAt("2026-12-02", 10, 0)
	addSlack(t, st, m.ID, "p", "s1", "1764000000.000100", "https://x.slack.com/archives/C1/p1", strp("배포 전에 <@U0MEMBER01> 확인 부탁드려요. 오늘 안에요"), at)
	addSlack(t, st, m.ID, "p", "s2", "1764000001.000100", "https://x.slack.com/archives/C1/p2", strp("다른 이야기"), at)
	ev := func(id, quote string, excluded any) {
		exec(t, st, `INSERT INTO evidence (id, member_id, axis_key, source_kind, source_id, observed_at, mode, grade, quote, excluded_at, created_at)
			VALUES (?, ?, 'intake', 'slack', 'p', ?, 'said', 'G2', ?, ?, ?)`, id, m.ID, day(2), quote, excluded, day(2))
	}
	ev("e-raw", "확인 부탁드려요", nil)
	ev("e-named", "@지은 확인 부탁", nil)
	ev("e-none", "어디에도 없는 인용 <@U0MEMBER01>", nil)
	ev("e-out", "다른 이야기", day(1))

	got, err := st.BasisPosts(ctx, []string{"e-raw", "e-named", "e-none", "e-out"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("excluded evidence must be left out: %+v", got)
	}
	for _, id := range []string{"e-raw", "e-named"} {
		p := got[id]
		if p.Text != "배포 전에 @지은 확인 부탁드려요. 오늘 안에요" || p.At != at || p.Place == nil || *p.Place != "dev" || p.Permalink == nil || *p.Permalink != "https://x.slack.com/archives/C1/p1" {
			t.Fatalf("%s post %+v", id, p)
		}
	}
	if p := got["e-none"]; p.Text != "어디에도 없는 인용 @지은" || p.Place != nil || p.Permalink != nil || p.At != day(2) {
		t.Fatalf("unlinked post %+v", p)
	}
	var linked int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM evidence WHERE slack_message_id = 's1'`).Scan(&linked); err != nil || linked != 2 {
		t.Fatalf("links kept: %d %v", linked, err)
	}
}

// 요즘 변화의 '왜' 줄: 근거 글 수로 세고, 2개 이하면 약하다. 글이 준 것은 글이 적은 게 근거라 약하지 않다.
func TestDriftBasisFromPosts(t *testing.T) {
	posts := []DriftPost{
		{ID: "s1", Channel: "dev", Text: strp("밤 글"), PostedAt: "2026-12-02T14:00:00Z", Permalink: "https://x/p1"},
		{ID: "s2", Channel: "dev", Text: nil, PostedAt: "2026-11-30T14:00:00Z"},
	}
	b := driftBasis("22시 이후에 쓴 글", signals.RuleLateNight, posts)
	if b.Why == "" || b.Count != 2 || !b.Weak || len(b.Days) != 2 || b.Posts[0].Text != "밤 글" || b.Posts[1].Permalink != nil {
		t.Fatalf("late night basis %+v", b)
	}
	if d := driftBasis("최근 7일에 쓴 채널 글", signals.RulePostsDrop, posts[:1]); d.Weak || d.Count != 1 {
		t.Fatalf("posts drop must not be weak: %+v", d)
	}
}

// 이번 주 '이렇게': 근거가 약한 잘 맞는 것은 건너뛰고, 근거가 3개 이상인 첫 줄과 그 근거를 낸다.
func TestCareHowToSkipsWeakItems(t *testing.T) {
	m := Member{ID: "m1", DisplayName: "지은"}
	posts := map[string]BasisPost{}
	for _, id := range []string{"a", "b", "c", "d"} {
		posts[id] = BasisPost{EvidenceID: id, At: "2026-12-0" + string(rune('1'+len(posts))) + "T01:00:00Z"}
	}
	in := weekInputs{
		portraits: map[string]PortraitRecord{"m1": {Items: []PortraitItem{
			{Kind: PortraitWorks, Text: "약한 줄", Why: "한 번 본 일", EvidenceIDs: []string{"a", "b"}},
			{Kind: PortraitAvoid, Text: "피할 것", EvidenceIDs: []string{"a", "b", "c"}},
			{Kind: PortraitWorks, Text: "강한 줄", Why: "먼저 물어본 일", EvidenceIDs: []string{"b", "c", "d"}},
		}}},
		posts: posts,
	}
	item := careItem(m, []CareReason{{Kind: CareKudo}}, in)
	if item.HowTo != "강한 줄" || item.HowToBasis == nil || item.HowToBasis.Count != 3 || item.HowToBasis.Why != "먼저 물어본 일" {
		t.Fatalf("how to %q %+v", item.HowTo, item.HowToBasis)
	}
	in.portraits["m1"].Items[2].EvidenceIDs = []string{"c"}
	if item := careItem(m, []CareReason{{Kind: CareKudo}}, in); item.HowTo != "" || item.HowToBasis != nil {
		t.Fatalf("only weak lines must leave how to empty: %q", item.HowTo)
	}
}
