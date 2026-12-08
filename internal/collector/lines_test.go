package collector

import (
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/slackpull"
)

// oss-r7: the terminal summaries say "1 message", "2 messages" — every count
// with a noun picks the English singular at 1 and the plural otherwise.
// Korean has no plural, so its text stays the same for 1 and 2.
func TestSummaryLinesEnglishPlural(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	cases := []struct{ name, one, two string }{
		{"slack", slackDoneLine(1, 1, 1, ""), slackDoneLine(2, 2, 2, "")},
		{"people", peopleDoneLine(1, 1), peopleDoneLine(2, 2)},
		{"calendar", calendarDoneLine(1, 1, 1), calendarDoneLine(2, 2, 2)},
		{"cx", cxDoneLine(1, 1, "", 1, 1, 1), cxDoneLine(2, 2, "", 2, 2, 2)},
		{"activity", activityDoneLine(1, 1, 1), activityDoneLine(2, 2, 2)},
		{"catalog", catalogDoneLine(1, 1), catalogDoneLine(2, 2)},
		{"request", requestRunLine("done", 1, 1), requestRunLine("done", 2, 2)},
	}
	want := map[string][2]string{
		"slack":    {"1 target, 1 message uploaded, 1 member failed", "2 targets, 2 messages uploaded, 2 members failed"},
		"people":   {", 1 Slack user (1 mentioned each other)", ", 2 Slack users (2 mentioned each other)"},
		"calendar": {"calendar: 1 member, 1 1:1 event, 1 1:1 not matched to a member", "calendar: 2 members, 2 1:1 events, 2 1:1s not matched to a member"},
		"cx":       {"CX 1 channel, 1 post; 1 repository, 1 PR; 1 failed", "CX 2 channels, 2 posts; 2 repositories, 2 PRs; 2 failed"},
		"activity": {"Code host·Jira activity: 1 member read, 1 item uploaded, 1 failure", "Code host·Jira activity: 2 member reads, 2 items uploaded, 2 failures"},
		"catalog":  {"Code host lists: 1 host uploaded, 1 failure", "Code host lists: 2 hosts uploaded, 2 failures"},
		"request":  {"Fetch now done — 1 message uploaded, 1 Slack user", "Fetch now done — 2 messages uploaded, 2 Slack users"},
	}
	for _, c := range cases {
		if c.one != want[c.name][0] {
			t.Errorf("%s at 1: %q, want %q", c.name, c.one, want[c.name][0])
		}
		if c.two != want[c.name][1] {
			t.Errorf("%s at 2: %q, want %q", c.name, c.two, want[c.name][1])
		}
	}
}

func TestSummaryLinesKoreanUnchanged(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko")
	for got, want := range map[string]string{
		slackDoneLine(1, 2, 0, ""):    "대상 1명, 올린 메시지 2건, 못 읽은 팀원 0명",
		peopleDoneLine(3, 2):          ", 슬랙 사용자 3명(서로 부른 사람 2명)",
		calendarDoneLine(2, 2, 2):     "캘린더 팀원 2명, 1:1 일정 2건, 팀원과 맞지 않은 1:1 2건",
		cxDoneLine(1, 3, "", 1, 1, 0): "CX 채널 1개 글 3건, 저장소 1개 PR 1건, 못 읽은 곳 0",
		activityDoneLine(1, 4, 0):     "코드 호스트·Jira 활동 팀원 1번, 올린 일 4건, 실패 0번",
		catalogDoneLine(3, 0):         "코드 호스트 목록 3곳 올림, 실패 0곳",
		requestRunLine("끝남", 2, 1):    "지금 가져오기 끝남 — 올린 메시지 2건, 슬랙 사용자 1명",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The real run, in English: one target and two messages.
func TestCollectOnceEnglishSummary(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	slack, chiron := standardSlack(), &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, errOut := e.run(t)
	if code != 0 || !strings.Contains(out, "chiron collect slack: 1 target, 2 messages uploaded, 0 members failed") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	t.Log(strings.TrimSpace(out))
}
