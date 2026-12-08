package signals

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// testNow = 2026-11-25 18:00 서울(수). 지금 = 11/19~11/25, 평소 = 9/24~11/18.

// steady is 8 weeks of the usual: 2 posts a day on weekdays, 60 characters,
// one of the two with ! or emoji, one thread reply of 10 minutes a day.
func steady(from, to string) []ActivityDay {
	var out []ActivityDay
	start, _ := time.ParseInLocation("2006-01-02", from, ActivityZone)
	end, _ := time.ParseInLocation("2006-01-02", to, ActivityZone)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		out = append(out, ActivityDay{Day: d.Format("2006-01-02"), Posts: 2, Measured: 2, Chars: 120, Expressive: 1, ReplySecs: []int{600}})
	}
	return out
}

func text(s string) *string { return &s }

// 첫 수집이 과거 8주를 가져오므로(설계 결정 12-03) 모인 과거로 바로 평소를 센다.
// 모인 과거가 2주보다 짧으면 비교하지 않는다.
func TestLatelyComparesFromTheCollectedPast(t *testing.T) {
	m := MemberInput{FirstActivity: "2026-11-01", Activity: steady("2026-11-01", "2026-11-18")}
	l := LatelyOf(&m, testNow)
	// 평소 = 11/1~11/18(18일), 평일 13일 × 2개 = 26개 → 주 10.1개. 지금 글 0개.
	if !l.Ready || l.BaseDays != 18 || !l.HasData || math.Abs(l.Posts.Usual-26/(18.0/7)) > 1e-9 {
		t.Fatalf("ready %v base %d data %v usual %v", l.Ready, l.BaseDays, l.HasData, l.Posts.Usual)
	}
	def, _ := PresetRules(PresetNormal)
	if !l.Flagged(RulePostsDrop, def[RulePostsDrop].Params) {
		t.Error("posts_drop not flagged against 18 days of the past")
	}

	// 팀 첫 수집일이 더 이르면 글 없던 날도 평소에 든다(26개 ÷ 8주 → 주 3.25개).
	m.CollectedFrom = "2026-09-24"
	if l := LatelyOf(&m, testNow); !l.Ready || l.BaseDays != 56 || l.Posts.Usual != 3.25 {
		t.Fatalf("collected from 9/24: ready %v base %d usual %v", l.Ready, l.BaseDays, l.Posts.Usual)
	}

	short := MemberInput{FirstActivity: "2026-11-12", Activity: steady("2026-11-12", "2026-11-18")}
	l = LatelyOf(&short, testNow)
	if l.Ready || l.BaseDays != 7 || !l.HasData {
		t.Fatalf("7 days of the past: ready %v base %d", l.Ready, l.BaseDays)
	}
	// 지금 글이 하나도 없어도 모인 과거가 짧으면 말투 신호를 띄우지 않는다.
	for _, k := range []RuleKey{RulePostsDrop, RuleToneShorter, RuleTonePlainer, RuleReplySlower} {
		if l.Flagged(k, Params{Percent: 1, Factor: 1}) {
			t.Errorf("%s flagged with 7 days of the past", k)
		}
	}
}

func TestLatelyComparesWithOwnUsual(t *testing.T) {
	m := MemberInput{FirstActivity: "2026-09-24", Activity: append(steady("2026-09-24", "2026-11-18"),
		// 최근 7일: 글 3개, 평균 20자, 느낌표·이모지 없음, 답 2시간
		ActivityDay{Day: "2026-11-20", Posts: 2, Measured: 2, Chars: 40, ReplySecs: []int{7200}},
		ActivityDay{Day: "2026-11-24", Posts: 1, Measured: 1, Chars: 20, ReplySecs: []int{7200}},
	)}
	l := LatelyOf(&m, testNow)
	if !l.Ready || l.BaseDays != 56 {
		t.Fatalf("ready %v base %d", l.Ready, l.BaseDays)
	}
	if l.Posts.Usual != 10 || l.Posts.Now != 3 || l.Length.Usual != 60 || l.Length.Now != 20 || l.Expressive.Usual != 0.5 || l.Expressive.Now != 0 {
		t.Fatalf("metrics %+v", l)
	}
	def, _ := PresetRules(PresetNormal)
	for _, k := range []RuleKey{RulePostsDrop, RuleToneShorter, RuleTonePlainer, RuleReplySlower} {
		if !l.Flagged(k, def[k].Params) {
			t.Errorf("%s not flagged", k)
		}
	}
	// 문턱을 높이면(90% 이상 줄어야) 글 수 70% 감소는 걸리지 않는다.
	if l.Flagged(RulePostsDrop, Params{Percent: 90}) {
		t.Error("posts_drop flagged at 90%")
	}
	if got := LatelyLine(l, RuleToneShorter).Text(); got != "최근 7일 글 평균 20자 · 평소 평균 60자" {
		t.Errorf("line %q", got)
	}
	if got := LatelyLine(l, RuleReplySlower).Text(); got != "스레드 답까지 중앙값 최근 7일 2시간 · 평소 10분" {
		t.Errorf("line %q", got)
	}
	if got := LatelyChange(l, RuleReplySlower).Text(); got != "최근 스레드 답이 평소보다 느려졌어요(최근 7일 중앙값 2시간 · 평소 10분)" {
		t.Errorf("change %q", got)
	}
	if got := LatelyChange(l, RulePostsDrop).Text(); got != "최근 채널 글이 평소보다 줄었어요(최근 7일 3개 · 평소 주 10개)" {
		t.Errorf("change %q", got)
	}
}

func TestLateNightAndWeekendAreFixedLines(t *testing.T) {
	at := func(day string, h int) time.Time {
		d, _ := time.ParseInLocation("2006-01-02", day, ActivityZone)
		return d.Add(time.Duration(h) * time.Hour)
	}
	m := MemberInput{FirstActivity: "2026-11-19",
		Activity: []ActivityDay{
			{Day: "2026-11-19", Posts: 1, LateNight: 1}, {Day: "2026-11-20", Posts: 1, LateNight: 1},
			{Day: "2026-11-22", Posts: 1, Weekend: 1},
		},
		RecentPosts: []ActivityPost{
			{ID: "p1", Channel: "dev", Text: text("배포 끝"), PostedAt: at("2026-11-19", 23), LateNight: true, ReplySecs: -1},
			{ID: "p2", Channel: "dev", PostedAt: at("2026-11-20", 1), LateNight: true, ReplySecs: -1},
			{ID: "p3", Channel: "ops", Text: text("확인"), PostedAt: at("2026-11-22", 14), Weekend: true, ReplySecs: -1},
		}}
	res := evalOne(t, DefaultConfig(), m)
	if got := byRule(res, RuleLateNight); len(got) != 0 {
		t.Fatalf("late_night with 2 days: %+v", got)
	}
	wk := byRule(res, RuleWeekend)
	if len(wk) != 1 || wk[0].Title != "주말에 활동했어요" || wk[0].Basis[0] != "최근 7일 주말: 11/22(일)" {
		t.Fatalf("weekend %+v", wk)
	}
	if wk[0].Refs.MessageIDs[0] != "p3" || wk[0].Refs.Dates[0] != "2026-W48" {
		t.Errorf("refs %+v", wk[0].Refs)
	}
	m.Activity = append(m.Activity, ActivityDay{Day: "2026-11-24", Posts: 1, LateNight: 1})
	late := byRule(evalOne(t, DefaultConfig(), m), RuleLateNight)
	if len(late) != 1 || late[0].Basis[0] != "최근 7일 중 3일: 11/19(목) · 11/20(금) · 11/24(화)" {
		t.Fatalf("late_night %+v", late)
	}
	// 지운 글(p2)도 근거 링크로 남는다, 최신 순.
	if ids := late[0].Refs.MessageIDs; len(ids) != 2 || ids[0] != "p2" {
		t.Errorf("late ids %v", ids)
	}
	// 꺼 두면 띄우지 않는다.
	cfg := DefaultConfig()
	cfg.Base[RuleWeekend] = Rule{Enabled: false}
	if got := byRule(evalOne(t, cfg, m), RuleWeekend); len(got) != 0 {
		t.Errorf("switched-off weekend fired")
	}
}

// 날짜를 세는 줄(22시 이후·주말)의 근거는 문장에 든 날마다 그날 가장 늦은 글 하나다. 한 날 새벽에
// 글이 몰려 있어도 근거가 그날 글로만 채워지지 않는다(문장 날짜 = 근거 날짜).
func TestLateNightPostsCoverEveryDayOfTheLine(t *testing.T) {
	at := func(day string, h, m int) time.Time {
		d, _ := time.ParseInLocation("2006-01-02", day, ActivityZone)
		return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	days := []string{"2026-11-19", "2026-11-20", "2026-11-22", "2026-11-23", "2026-11-25"}
	m := MemberInput{FirstActivity: "2026-11-19"}
	n := 0
	for _, d := range days {
		m.Activity = append(m.Activity, ActivityDay{Day: d, Posts: 1, LateNight: 1})
		m.RecentPosts = append(m.RecentPosts, ActivityPost{ID: fmt.Sprintf("p%d", n), PostedAt: at(d, 23, 0), LateNight: true, ReplySecs: -1})
		n++
	}
	// 마지막 날 새벽에 6개가 몰려 있다.
	for i := range 6 {
		m.RecentPosts = append(m.RecentPosts, ActivityPost{ID: fmt.Sprintf("p%d", n), PostedAt: at("2026-11-25", 1, 10+i*5), LateNight: true, ReplySecs: -1})
		n++
	}
	l := LatelyOf(&m, testNow)
	posts := LatelyPosts(&m, RuleLateNight)
	var got []string
	for _, p := range posts {
		got = append(got, ActivityDayOf(p.PostedAt))
	}
	want := []string{"2026-11-25", "2026-11-23", "2026-11-22", "2026-11-20", "2026-11-19"}
	if fmt.Sprint(got) != fmt.Sprint(want) || len(l.LateDays) != len(posts) {
		t.Fatalf("late posts by day %v (line days %v), want %v", got, l.LateDays, want)
	}
	// 그날 가장 늦은 글: 11/25 은 23시 글.
	if !posts[0].PostedAt.Equal(at("2026-11-25", 23, 0)) {
		t.Errorf("latest of the day %v", posts[0].PostedAt)
	}
	// 주말도 같다: 토·일 이틀이면 근거 2개(날마다 1개).
	w := MemberInput{RecentPosts: []ActivityPost{
		{ID: "w1", PostedAt: at("2026-11-22", 10, 0), Weekend: true}, {ID: "w2", PostedAt: at("2026-11-22", 11, 0), Weekend: true},
		{ID: "w3", PostedAt: at("2026-11-22", 12, 0), Weekend: true}, {ID: "w4", PostedAt: at("2026-11-21", 9, 0), Weekend: true}}}
	if wp := LatelyPosts(&w, RuleWeekend); len(wp) != 2 || wp[0].ID != "w3" || wp[1].ID != "w4" {
		t.Errorf("weekend posts %+v", wp)
	}
}

func TestLatelyRuleParamsValidate(t *testing.T) {
	for _, tc := range []struct {
		k  RuleKey
		p  Params
		ok bool
	}{
		{RuleToneShorter, Params{Percent: 40}, true},
		{RuleToneShorter, Params{Percent: 0}, false},
		{RulePostsDrop, Params{Percent: 101}, false},
		{RuleReplySlower, Params{Factor: 0.5}, false},
		{RuleLateNight, Params{}, true},
	} {
		err := Config{Base: map[RuleKey]Rule{tc.k: {Enabled: true, Params: tc.p}}}.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s %+v: err %v", tc.k, tc.p, err)
		}
	}
}
