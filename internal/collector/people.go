package collector

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// 팀원 추가의 슬랙 사용자 검색과 기본 추천.
// 서버가 targets 응답에서 people.due 를 주면(하루 한 번) 이 수집기가
//  1. auth.test 로 '나'의 사용자 ID 를 알고,
//  2. users.list 로 워크스페이스 사람을 읽어(봇·앱·삭제·게스트·초대만 받은 사람·나 제외)
//     이름·표시명·직함·이메일·사진만 올리고,
//  3. search.messages 로 최근 days 일의 `from:<@나>`(내가 부름)와 `<@나>`(나를 부름)를 읽어
//     상대별 횟수만 센다. 메시지 본문은 이 함수 안 메모리에서만 쓰고 버린다 — 올리는 것은
//     상대 ID·방향·횟수·기간뿐이다. 채널 글만 센다(DM·그룹 DM·봇 글 제외, 팀원 글 수집과 같은 범위).

// [제안값] users.list 200명 × 100쪽(2만 명), 방향마다 search.messages 100건 × 10쪽.
const (
	maxUserPages    = 100
	maxMentionPages = 10
)

// mentionPattern is a user mention in Slack message text: <@U…> or <@U…|name>.
var mentionPattern = regexp.MustCompile(`<@([UW][A-Z0-9]{6,20})(?:\|[^>]*)?>`)

// PeopleSummary is one directory refresh (counts only, for the log line).
type PeopleSummary struct {
	People  int // 올린 사람 수
	Counted int // 횟수가 하나라도 있는 사람 수
}

// syncPeople reads the directory and the mention counts and uploads both.
func syncPeople(ctx context.Context, chiron *Chiron, slack *Slack, runID string, now time.Time, days int) (PeopleSummary, error) {
	self, err := slack.AuthTest(ctx)
	if err != nil {
		return PeopleSummary{}, err
	}
	if !slackpull.ValidUserID(self) {
		return PeopleSummary{}, &SlackError{Code: "slack_error", Slack: "auth_test_user"}
	}
	people, err := readDirectory(ctx, slack, self)
	if err != nil {
		return PeopleSummary{}, err
	}
	if err := uploadPeople(ctx, chiron, runID, people); err != nil {
		return PeopleSummary{}, err
	}
	known := make(map[string]bool, len(people))
	for _, p := range people {
		known[p.ID] = true
	}
	if days <= 0 || days > slackpull.MentionDays {
		days = slackpull.MentionDays
	}
	since := now.Local().AddDate(0, 0, -days)
	counts, err := countMentions(ctx, slack, self, known, since)
	if err != nil {
		return PeopleSummary{People: len(people)}, err
	}
	up := slackpull.MentionsUpload{RunID: runID, Since: since.Format("2006-01-02"), Until: now.Local().Format("2006-01-02"), Counts: counts}
	if err := chiron.Mentions(ctx, up); err != nil {
		return PeopleSummary{People: len(people)}, err
	}
	counted := map[string]bool{}
	for _, c := range counts {
		counted[c.User] = true
	}
	return PeopleSummary{People: len(people), Counted: len(counted)}, nil
}

// readDirectory pages through users.list and keeps the workspace people.
func readDirectory(ctx context.Context, slack *Slack, self string) ([]store.SlackPerson, error) {
	out := []store.SlackPerson{}
	cursor := ""
	for page := 0; page < maxUserPages; page++ {
		res, err := slack.UsersList(ctx, cursor)
		if err != nil {
			return nil, err
		}
		for _, u := range res.Members {
			if p, ok := workspacePerson(u, self); ok {
				out = append(out, p)
			}
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return out, nil
}

// workspacePerson: a full member of the workspace other than the owner — not
// a bot or app, not deleted, not a guest (multi- or single-channel), not an
// invitation that was never accepted. Only name, display name, title, e-mail
// and the 72px picture are kept.
func workspacePerson(u DirectoryUser, self string) (store.SlackPerson, bool) {
	switch {
	case u.ID == "" || u.ID == self || u.ID == "USLACKBOT":
		return store.SlackPerson{}, false
	case u.Deleted || u.IsBot || u.IsAppUser:
		return store.SlackPerson{}, false
	case u.IsRestricted || u.IsUltraRestricted || u.IsInvitedUser:
		return store.SlackPerson{}, false
	}
	name := firstNonEmpty(u.Profile.RealName, u.RealName, u.Profile.DisplayName, u.Name)
	if name == "" {
		return store.SlackPerson{}, false
	}
	display := u.Profile.DisplayName
	if display == name {
		display = ""
	}
	return store.SlackPerson{ID: u.ID, Name: name, DisplayName: display, Title: u.Profile.Title, Email: u.Profile.Email, ImageURL: u.Profile.Image72}, true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// uploadPeople sends the directory in parts of at most
// slackpull.CollectorPartBytes and slackpull.MaxPeoplePart people; the last
// part (More false) tells the server the run is complete. An empty directory
// is one empty last part.
func uploadPeople(ctx context.Context, chiron *Chiron, runID string, people []store.SlackPerson) error {
	head, err := json.Marshal(slackpull.PeopleUpload{RunID: runID, People: []store.SlackPerson{}, More: true})
	if err != nil {
		return err
	}
	parts := [][]store.SlackPerson{}
	cur, size := []store.SlackPerson{}, len(head)
	for _, p := range people {
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		add := len(b) + 1
		if len(cur) > 0 && (size+add > slackpull.CollectorPartBytes || len(cur) >= slackpull.MaxPeoplePart) {
			parts = append(parts, cur)
			cur, size = []store.SlackPerson{}, len(head)
		}
		cur = append(cur, p)
		size += add
	}
	parts = append(parts, cur)
	for i, part := range parts {
		if err := chiron.People(ctx, slackpull.PeopleUpload{RunID: runID, People: part, More: i < len(parts)-1}); err != nil {
			return err
		}
	}
	return nil
}

// countMentions counts, per directory person, the owner's channel messages
// that mention them (out) and their channel messages that mention the owner
// (in). Each message counts once per person. The text is read here and dropped.
func countMentions(ctx context.Context, slack *Slack, self string, known map[string]bool, since time.Time) ([]store.SlackMention, error) {
	// Slack search's after: is exclusive, so one more day back.
	after := " after:" + since.AddDate(0, 0, -1).Format("2006-01-02")
	out, in := map[string]int{}, map[string]int{}
	err := searchPages(ctx, slack, "from:<@"+self+">"+after, func(m Match) {
		if m.User != self || !keep(m, self) {
			return
		}
		seen := map[string]bool{}
		for _, g := range mentionPattern.FindAllStringSubmatch(m.Text, -1) {
			if id := g[1]; id != self && known[id] && !seen[id] {
				seen[id] = true
				out[id]++
			}
		}
	})
	if err != nil {
		return nil, err
	}
	err = searchPages(ctx, slack, "<@"+self+">"+after, func(m Match) {
		if m.User == self || !known[m.User] || !keep(m, m.User) {
			return
		}
		for _, g := range mentionPattern.FindAllStringSubmatch(m.Text, -1) {
			if g[1] == self {
				in[m.User]++
				return
			}
		}
	})
	if err != nil {
		return nil, err
	}
	counts := []store.SlackMention{}
	for id, n := range out {
		counts = append(counts, store.SlackMention{User: id, Direction: store.MentionOut, Times: n})
	}
	for id, n := range in {
		counts = append(counts, store.SlackMention{User: id, Direction: store.MentionIn, Times: n})
	}
	if len(counts) > slackpull.MaxMentionRows {
		counts = counts[:slackpull.MaxMentionRows]
	}
	return counts, nil
}

// searchPages calls each for every match of up to maxMentionPages pages.
func searchPages(ctx context.Context, slack *Slack, query string, each func(Match)) error {
	for page := 1; page <= maxMentionPages; page++ {
		res, err := slack.SearchMessages(ctx, query, page)
		if err != nil {
			return err
		}
		for _, m := range res.Matches {
			each(m)
		}
		if page >= res.Pages {
			return nil
		}
	}
	return nil
}
