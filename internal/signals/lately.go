package signals

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// 요즘 변화(v5 ③): 슬랙 글의 양·길이·표현·스레드 답 시간을 본인의 평소(최근 7일
// 앞, 모은 과거 글 최대 8주)와 비교하고, 22시 이후·주말 활동은 고정 기준으로 본다. 기분을 짐작하지 않고,
// 점수를 매기지 않고, 다른 사람과 비교하지 않는다 — 문구는 관찰만 쓴다.

// ActivityZone is the day the activity counts use: Asia/Seoul (the owner's
// day, as the home cards; no DST so a fixed zone is enough).
var ActivityZone = time.FixedZone("Asia/Seoul", 9*60*60)

// [제안값] windows and the smallest samples a comparison needs.
const (
	LatelyRecentDays = 7  // 지금 = 최근 7일
	LatelyBaseDays   = 56 // 평소 = 그 앞 최대 8주
	// LatelyMinBaseDays: 평소로 삼을 과거가 이만큼은 모여야 비교한다. 첫 수집이
	// 과거 8주를 가져오므로(설계 결정 12-03) 보통 첫날부터 비교된다.
	LatelyMinBaseDays = 14

	DefaultToneShorterPercent = 40 // tone_shorter: 평균 글자 수가 40% 이상 줄면
	DefaultTonePlainerPercent = 50 // tone_plainer: 느낌표·이모지 든 글 비율이 50% 이상 줄면
	DefaultPostsDropPercent   = 50 // posts_drop: 주당 글 수가 50% 이상 줄면
	DefaultReplySlowerFactor  = 2  // reply_slower: 스레드 답 시간 중앙값이 2배 이상이면

	LateNightMinDays  = 3 // late_night(고정): 최근 7일 중 22시 이후 활동한 날 ≥ 3
	WeekendMinPosts   = 1 // weekend(고정): 최근 7일 주말 활동 ≥ 1
	LateNightFromHour = 22
	LateNightToHour   = 5 // 0~5시 전도 22시 이후로 센다

	minRecentPosts      = 3       // 길이·표현: 최근 7일 잰 글 ≥ 3
	minBasePosts        = 8       // 길이·표현: 평소 잰 글 ≥ 8
	minUsualWeeklyPosts = 3.0     // posts_drop: 평소 주 3개 이상 쓰던 사람만
	minExpressiveShare  = 0.2     // tone_plainer: 평소 20% 이상 쓰던 사람만
	minRecentReplies    = 2       // reply_slower: 최근 답 ≥ 2
	minBaseReplies      = 4       // reply_slower: 평소 답 ≥ 4
	minSlowReplySecs    = 30 * 60 // reply_slower: 지금 중앙값이 30분은 넘어야
	maxLatelyPosts      = 5       // 행마다 근거 글 최대 수
)

// ActivityDay is one activity_daily row (a Seoul day).
type ActivityDay struct {
	Day        string // YYYY-MM-DD
	Posts      int
	Measured   int // posts whose text was there to measure
	Chars      int
	Expressive int
	ReplySecs  []int
	LateNight  int
	Weekend    int
}

// ActivityPost is one recent channel post, kept as evidence for a row.
// Text nil = removed by the retention policy (only the link is left).
type ActivityPost struct {
	ID         string
	Channel    string
	Text       *string
	PostedAt   time.Time
	Permalink  string
	Chars      int
	Expressive bool
	ReplySecs  int // -1 = not a thread reply
	LateNight  bool
	Weekend    bool
}

// IsLateNight: 22시 이후 또는 5시 전(서울).
func IsLateNight(t time.Time) bool {
	h := t.In(ActivityZone).Hour()
	return h >= LateNightFromHour || h < LateNightToHour
}

// IsWeekend: 토·일(서울).
func IsWeekend(t time.Time) bool {
	wd := t.In(ActivityZone).Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// ActivityDayOf is the Seoul day of t as YYYY-MM-DD.
func ActivityDayOf(t time.Time) string { return t.In(ActivityZone).Format("2006-01-02") }

// Metric is one compared value: Usual over the collected past (up to 8 weeks), Now over the last 7
// days, with the sample sizes behind each.
type Metric struct {
	Usual, Now   float64
	UsualN, NowN int
}

// Lately is one member's comparison now.
type Lately struct {
	HasData     bool   // any activity in the 9 weeks
	Ready       bool   // at least LatelyMinBaseDays of the past behind the last 7 days
	BaseDays    int    // days the usual covers (collected past before the last 7 days, at most 8 weeks)
	Posts       Metric // per week
	Length      Metric // mean characters per measured post
	Expressive  Metric // share (0..1) of measured posts with ! or emoji
	ReplyTime   Metric // median seconds to a thread reply
	LateDays    []string
	WeekendDays []string
}

// LatelyOf computes Lately for one member at now. The usual starts where the
// collection does (MemberInput.CollectedFrom, else the member's first post day)
// and goes back at most 8 weeks before the last 7 days.
func LatelyOf(m *MemberInput, now time.Time) Lately {
	today := now.In(ActivityZone)
	day0 := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, ActivityZone)
	recentDay := day0.AddDate(0, 0, -(LatelyRecentDays - 1))
	recentFrom := recentDay.Format("2006-01-02")
	baseFrom := day0.AddDate(0, 0, -(LatelyRecentDays + LatelyBaseDays - 1)).Format("2006-01-02")
	todayS := day0.Format("2006-01-02")

	var l Lately
	if first, ok := coverStart(m, day0); ok {
		baseStart := first
		if b, _ := time.ParseInLocation("2006-01-02", baseFrom, ActivityZone); baseStart.Before(b) {
			baseStart = b
		}
		if days := int(recentDay.Sub(baseStart).Hours() / 24); days > 0 {
			l.BaseDays = days
		}
		l.Ready = l.BaseDays >= LatelyMinBaseDays
	}
	var base, recent struct {
		posts, measured, chars, expressive int
		replies                            []int
	}
	for _, d := range m.Activity {
		if d.Day < baseFrom || d.Day > todayS {
			continue
		}
		if d.Posts > 0 {
			l.HasData = true
		}
		b := &base
		if d.Day >= recentFrom {
			b = &recent
			if d.LateNight > 0 {
				l.LateDays = append(l.LateDays, d.Day)
			}
			if d.Weekend > 0 {
				l.WeekendDays = append(l.WeekendDays, d.Day)
			}
		}
		b.posts += d.Posts
		b.measured += d.Measured
		b.chars += d.Chars
		b.expressive += d.Expressive
		b.replies = append(b.replies, d.ReplySecs...)
	}
	sort.Strings(l.LateDays)
	sort.Strings(l.WeekendDays)
	usualWeekly := 0.0
	if l.BaseDays > 0 {
		usualWeekly = float64(base.posts) / (float64(l.BaseDays) / 7)
	}
	l.Posts = Metric{Usual: usualWeekly, Now: float64(recent.posts), UsualN: base.posts, NowN: recent.posts}
	l.Length = Metric{Usual: ratio(base.chars, base.measured), Now: ratio(recent.chars, recent.measured), UsualN: base.measured, NowN: recent.measured}
	l.Expressive = Metric{Usual: ratio(base.expressive, base.measured), Now: ratio(recent.expressive, recent.measured), UsualN: base.measured, NowN: recent.measured}
	l.ReplyTime = Metric{Usual: median(base.replies), Now: median(recent.replies), UsualN: len(base.replies), NowN: len(recent.replies)}
	return l
}

// coverStart is the first collected day: the earlier of the team's first
// collected day and the member's first post day (not after today).
func coverStart(m *MemberInput, day0 time.Time) (time.Time, bool) {
	first := ""
	for _, d := range []string{m.CollectedFrom, m.FirstActivity} {
		if d != "" && (first == "" || d < first) {
			first = d
		}
	}
	t, err := time.ParseInLocation("2006-01-02", first, ActivityZone)
	if first == "" || err != nil || t.After(day0) {
		return time.Time{}, false
	}
	return t, true
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func median(xs []int) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]int(nil), xs...)
	sort.Ints(s)
	n := len(s)
	if n%2 == 1 {
		return float64(s[n/2])
	}
	return float64(s[n/2-1]+s[n/2]) / 2
}

// dropped: now is at least pct% below usual.
func dropped(m Metric, pct int) bool {
	return m.Now <= m.Usual*(1-float64(pct)/100)
}

// Flagged reports whether a rule's condition holds for l (the rule's own
// params; enabled is the caller's).
func (l Lately) Flagged(k RuleKey, p Params) bool {
	switch k {
	case RulePostsDrop:
		return l.Ready && l.Posts.Usual >= minUsualWeeklyPosts && dropped(l.Posts, p.Percent)
	case RuleToneShorter:
		return l.Ready && l.Length.UsualN >= minBasePosts && l.Length.NowN >= minRecentPosts && dropped(l.Length, p.Percent)
	case RuleTonePlainer:
		return l.Ready && l.Expressive.UsualN >= minBasePosts && l.Expressive.NowN >= minRecentPosts &&
			l.Expressive.Usual >= minExpressiveShare && dropped(l.Expressive, p.Percent)
	case RuleReplySlower:
		return l.Ready && l.ReplyTime.UsualN >= minBaseReplies && l.ReplyTime.NowN >= minRecentReplies &&
			l.ReplyTime.Now >= minSlowReplySecs && l.ReplyTime.Now >= l.ReplyTime.Usual*p.Factor
	case RuleLateNight:
		return len(l.LateDays) >= LateNightMinDays
	case RuleWeekend:
		return len(l.WeekendDays) >= WeekendMinPosts
	}
	return false
}

// LatelyPosts are the recent posts behind a rule's row, newest first (for
// reply_slower the slowest replies first), at most 5. late_night and weekend
// count days, so they show the latest post of each day they count instead
// (one per day, every day of the sentence).
func LatelyPosts(m *MemberInput, k RuleKey) []ActivityPost {
	var out []ActivityPost
	for _, p := range m.RecentPosts {
		switch k {
		case RuleReplySlower:
			if p.ReplySecs < 0 {
				continue
			}
		case RuleLateNight:
			if !p.LateNight {
				continue
			}
		case RuleWeekend:
			if !p.Weekend {
				continue
			}
		case RuleToneShorter, RuleTonePlainer:
			if p.Text == nil {
				continue
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if k == RuleReplySlower && out[i].ReplySecs != out[j].ReplySecs {
			return out[i].ReplySecs > out[j].ReplySecs
		}
		return out[i].PostedAt.After(out[j].PostedAt)
	})
	if k == RuleLateNight || k == RuleWeekend {
		return onePerDay(out)
	}
	if len(out) > maxLatelyPosts {
		out = out[:maxLatelyPosts]
	}
	return out
}

// onePerDay keeps the first post of each Seoul day of posts sorted newest
// first: the latest post of every day.
func onePerDay(posts []ActivityPost) []ActivityPost {
	seen := map[string]bool{}
	out := posts[:0]
	for _, p := range posts {
		if day := ActivityDayOf(p.PostedAt); !seen[day] {
			seen[day] = true
			out = append(out, p)
		}
	}
	return out
}

// latelyRules are the six rules in row order.
var latelyRules = []RuleKey{RulePostsDrop, RuleToneShorter, RuleTonePlainer, RuleReplySlower, RuleLateNight, RuleWeekend}

// latelySignal builds the rule's signal when its condition holds. The
// fingerprint is the rule + the ISO week, so one basis fires at most once a
// week; the message ids of the posts go in the refs (basis).
func latelyRule(k RuleKey) ruleFunc {
	return func(v *view, p Params) []Signal {
		l := LatelyOf(v.m, v.now)
		if !l.Flagged(k, p) {
			return nil
		}
		year, week := v.now.In(ActivityZone).ISOWeek()
		refs := Refs{Dates: []string{fmt.Sprintf("%d-W%02d", year, week)}}
		for _, post := range LatelyPosts(v.m, k) {
			refs.MessageIDs = append(refs.MessageIDs, post.ID)
		}
		return []Signal{v.newSignal(k, msg(latelyTitle[k]), []i18n.Msg{LatelyLine(l, k)},
			msg("screen.signal.next.ask_lately"), v.now, refs)}
	}
}

// LatelyLine is the basis line of a rule: what was seen, in counts only.
func LatelyLine(l Lately, k RuleKey) i18n.Msg {
	switch k {
	case RulePostsDrop:
		key := i18n.Plural(int(l.Posts.Now), "screen.signal.line.posts_drop_one", "screen.signal.line.posts_drop")
		return msg(key, arg("now", int(l.Posts.Now)), arg("usual", oneDecimal(l.Posts.Usual)))
	case RuleToneShorter:
		return msg("screen.signal.line.tone_shorter", arg("now", int(math.Round(l.Length.Now))), arg("usual", int(math.Round(l.Length.Usual))))
	case RuleTonePlainer:
		return msg("screen.signal.line.tone_plainer", arg("now", Percent(l.Expressive.Now)), arg("usual", Percent(l.Expressive.Usual)))
	case RuleReplySlower:
		return msg("screen.signal.line.reply_slower", lbl("now", Duration(l.ReplyTime.Now)), lbl("usual", Duration(l.ReplyTime.Usual)))
	case RuleLateNight:
		return msg("screen.signal.line.late_night", arg("days", len(l.LateDays)), arg("list", DayList(l.LateDays)))
	default:
		return msg("screen.signal.line.weekend", arg("list", DayList(l.WeekendDays)))
	}
}

// LatelyChange is the one sentence the member page shows for a flagged rule:
// what changed against the usual, with the two values in brackets.
func LatelyChange(l Lately, k RuleKey) i18n.Msg {
	key := latelyChange[k]
	switch k {
	case RulePostsDrop:
		return msg(key, arg("now", int(l.Posts.Now)), arg("usual", oneDecimal(l.Posts.Usual)))
	case RuleToneShorter:
		return msg(key, arg("now", int(math.Round(l.Length.Now))), arg("usual", int(math.Round(l.Length.Usual))))
	case RuleTonePlainer:
		return msg(key, arg("now", Percent(l.Expressive.Now)), arg("usual", Percent(l.Expressive.Usual)))
	case RuleReplySlower:
		return msg(key, lbl("now", Duration(l.ReplyTime.Now)), lbl("usual", Duration(l.ReplyTime.Usual)))
	case RuleLateNight:
		return msg(key, arg("days", len(l.LateDays)), arg("list", DayList(l.LateDays)))
	default:
		return msg(key, arg("list", DayList(l.WeekendDays)))
	}
}

func oneDecimal(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	if len(s) > 2 && s[len(s)-2:] == ".0" {
		return s[:len(s)-2]
	}
	return s
}

// Percent is a share as a whole percent.
func Percent(f float64) int { return int(math.Round(f * 100)) }

// Duration is seconds as "n분" or "n시간" (a message).
func Duration(secs float64) i18n.Msg {
	mins := int(math.Round(secs / 60))
	if mins < 60 {
		return msg("screen.lately.minutes", arg("n", max(mins, 1)))
	}
	return msg("screen.lately.hours", arg("n", oneDecimal(float64(mins)/60)))
}

// DayList is "11/29(토) · 11/30(일)" (en "11/29 Sat · 11/30 Sun") — the sentences put it after " — ", never in brackets (oss-r7 README check).
func DayList(days []string) string {
	out := ""
	for i, d := range days {
		t, err := time.ParseInLocation("2006-01-02", d, ActivityZone)
		if err != nil {
			continue
		}
		if i > 0 {
			out += " · "
		}
		out += i18n.T("screen.lately.day", fmt.Sprintf("%d/%d", int(t.Month()), t.Day()), i18n.T(weekdayKey[t.Weekday()]))
	}
	return out
}

var weekdayKey = map[time.Weekday]string{
	time.Sunday: "screen.lately.wd.sun", time.Monday: "screen.lately.wd.mon", time.Tuesday: "screen.lately.wd.tue",
	time.Wednesday: "screen.lately.wd.wed", time.Thursday: "screen.lately.wd.thu", time.Friday: "screen.lately.wd.fri",
	time.Saturday: "screen.lately.wd.sat",
}

var latelyChange = map[RuleKey]string{
	RulePostsDrop: "screen.lately.change.posts_drop", RuleToneShorter: "screen.lately.change.tone_shorter",
	RuleTonePlainer: "screen.lately.change.tone_plainer", RuleReplySlower: "screen.lately.change.reply_slower",
	RuleLateNight: "screen.lately.change.late_night", RuleWeekend: "screen.lately.change.weekend",
}

var latelyTitle = map[RuleKey]string{
	RulePostsDrop: "screen.signal.title.posts_drop", RuleToneShorter: "screen.signal.title.tone_shorter",
	RuleTonePlainer: "screen.signal.title.tone_plainer", RuleReplySlower: "screen.signal.title.reply_slower",
	RuleLateNight: "screen.signal.title.late_night", RuleWeekend: "screen.signal.title.weekend",
}
