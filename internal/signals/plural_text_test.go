package signals

import (
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// oss-r7 README check: an English count of 1 takes the singular noun, and the
// day list of the 22:00·weekend sentences sits after " — " in one layer of
// brackets at most ("12/1 Tue" in English, "12/1(화)" in Korean).
func TestLatelyDayListOneLayer(t *testing.T) {
	l := Lately{LateDays: []string{"2026-12-01", "2026-12-02"}, WeekendDays: []string{"2026-12-05"}}
	cases := map[string][2]string{
		"en": {"Active after 22:00 on 2 of the last 7 days — 12/1 Tue · 12/2 Wed", "Active on the weekend lately — 12/5 Sat"},
		"ko": {"최근 7일 중 2일 22시 이후에 활동했어요 — 12/1(화) · 12/2(수)", "최근 주말에 활동했어요 — 12/5(토)"},
	}
	for lang, want := range cases {
		t.Setenv(i18n.EnvLang, lang)
		for i, k := range []RuleKey{RuleLateNight, RuleWeekend} {
			got := LatelyChange(l, k).Text()
			if got != want[i] {
				t.Errorf("%s %s: %q, want %q", lang, k, got, want[i])
			}
			if head, _, ok := strings.Cut(got, " — "); !ok || strings.Contains(head, "(") {
				t.Errorf("%s %s: the day list is not after \" — \" outside brackets: %q", lang, k, got)
			}
		}
	}
}

func TestEnglishSingularCounts(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	one := Lately{Posts: Metric{Now: 1, Usual: 6}}
	if got := LatelyLine(one, RulePostsDrop).Text(); got != "Last 7 days 1 post · usual 6 a week" {
		t.Errorf("posts_drop: %q", got)
	}
	if got := lastCheckMsg(time.Now().UTC(), 1).Text(); !strings.HasSuffix(got, "(1 day ago)") {
		t.Errorf("last_check: %q", got)
	}
	for _, c := range []struct {
		cadence int
		limit   float64
		want    string
	}{
		{14, 21, "screen.signal.line.meeting_rule"},
		{1, 1.5, "screen.signal.line.meeting_rule_one"},
		{2, 0.96, "screen.signal.line.meeting_rule_limit_one"},
		{1, 1, "screen.signal.line.meeting_rule_one_one"},
	} {
		if got := meetingRuleKey(c.cadence, c.limit); got != c.want {
			t.Errorf("meetingRuleKey(%d, %v) = %s, want %s", c.cadence, c.limit, got, c.want)
		}
	}
	if got := i18n.T("screen.signal.line.meeting_rule_one_one", "1", "1", "1"); got != "1:1 cadence 1 day × 1 = 1 day" {
		t.Errorf("meeting_rule_one_one: %q", got)
	}
}
