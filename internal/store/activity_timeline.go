package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
)

// 활동 탭(v5 ④): 지난 30일, 연결한 곳에서 읽은 것을 시간순으로 — 슬랙 글(slack_messages),
// GitHub·Jira(activity_events), 1:1(meetings). 점수·합계·다른 사람과의 비교는 내지 않는다.

// [제안값] 활동 탭은 30일, 한 화면 300줄, 슬랙 글은 앞 140자.
const (
	activityViewDays  = 30 // 활동 탭은 지난 30일(되긁기 BackfillDays 와 따로)
	activityViewLimit = 300
	activitySnippet   = 140
)

// ActivityItem is one line of the 활동 tab.
type ActivityItem struct {
	Source string  `json:"source"` // s | g | j | m
	Kind   string  `json:"kind"`   // s: post|reply, g/j: activity_events.kind, m: meeting
	Key    *string `json:"key"`
	Title  *string `json:"title"` // 슬랙 글 앞부분(원문을 지웠으면 null), PR·이슈 제목
	State  *string `json:"state"`
	Place  *string `json:"place"` // 채널·저장소·프로젝트
	At     string  `json:"at"`
	URL    *string `json:"url"`
	// Host: g only — github | gitlab | bitbucket (027); nil for the other sources.
	Host *string `json:"host,omitempty"`
}

// ActivitySources says which sources were read for this member.
type ActivitySources struct {
	Slack     bool `json:"slack"`
	GitHub    bool `json:"github"`
	GitLab    bool `json:"gitlab"`
	Bitbucket bool `json:"bitbucket"`
	Jira      bool `json:"jira"`
}

// MemberActivityView is GET /v1/members/{id}/activity. Gaps are codes of
// what is not read for this member (the screen words them): dm (never),
// slack_off, github_off, jira_off, github_account, jira_account, others.
type MemberActivityView struct {
	Days    int             `json:"days"`
	From    string          `json:"from"`
	Items   []ActivityItem  `json:"items"`
	Sources ActivitySources `json:"sources"`
	Gaps    []string        `json:"gaps"`
}

// MemberActivity is the member's last 30 days, newest first.
func (s *SQLiteStore) MemberActivity(ctx context.Context, memberID string) (MemberActivityView, error) {
	m, err := s.GetMember(ctx, memberID)
	if err != nil {
		return MemberActivityView{}, err
	}
	from := s.now().AddDate(0, 0, -activityViewDays)
	view := MemberActivityView{Days: activityViewDays, From: formatTime(from), Items: []ActivityItem{}}
	for _, read := range []func(context.Context, string, string) ([]ActivityItem, error){s.slackItems, s.eventItems, s.meetingItems} {
		items, err := read(ctx, memberID, formatTime(from))
		if err != nil {
			return MemberActivityView{}, err
		}
		view.Items = append(view.Items, items...)
	}
	sort.SliceStable(view.Items, func(i, j int) bool { return view.Items[i].At > view.Items[j].At })
	if len(view.Items) > activityViewLimit {
		view.Items = view.Items[:activityViewLimit]
	}
	view.Sources, view.Gaps, err = s.activityGaps(ctx, m)
	return view, err
}

func (s *SQLiteStore) slackItems(ctx context.Context, memberID, from string) ([]ActivityItem, error) {
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT channel, permalink, text, posted_at FROM slack_messages
		WHERE member_id = ? AND posted_at >= ? ORDER BY posted_at DESC LIMIT ?`, memberID, from, activityViewLimit)
	if err != nil {
		return nil, wrapErr("activity slack", err)
	}
	defer rows.Close()
	out := []ActivityItem{}
	for rows.Next() {
		var channel, link, text sql.NullString
		it := ActivityItem{Source: "s", Kind: "post"}
		if err := rows.Scan(&channel, &link, &text, &it.At); err != nil {
			return nil, wrapErr("scan activity slack", err)
		}
		if strings.Contains(link.String, "thread_ts=") {
			it.Kind = "reply"
		}
		it.Place, it.URL = nullable(channel), nullable(link)
		if text.Valid {
			snippet := snip(renderMentions(text.String, names), activitySnippet)
			it.Title = &snippet
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) eventItems(ctx context.Context, memberID, from string) ([]ActivityItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source, kind, ext_key, title, state, place, at, url, COALESCE(host, '') FROM activity_events
		WHERE member_id = ? AND at >= ? ORDER BY at DESC LIMIT ?`, memberID, from, activityViewLimit)
	if err != nil {
		return nil, wrapErr("activity events", err)
	}
	defer rows.Close()
	out := []ActivityItem{}
	for rows.Next() {
		var it ActivityItem
		var key, title, host string
		var state, place, link sql.NullString
		if err := rows.Scan(&it.Source, &it.Kind, &key, &title, &state, &place, &it.At, &link, &host); err != nil {
			return nil, wrapErr("scan activity event", err)
		}
		if it.Source == "g" {
			h := EventHost(host)
			it.Host = &h
		}
		it.Key, it.Title = &key, &title
		it.State, it.Place, it.URL = nullable(state), nullable(place), nullable(link)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) meetingItems(ctx context.Context, memberID, from string) ([]ActivityItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT held_at FROM meetings WHERE member_id = ? AND status IN ('held', 'recorded')
		AND held_at IS NOT NULL AND held_at >= ? ORDER BY held_at DESC`, memberID, from)
	if err != nil {
		return nil, wrapErr("activity meetings", err)
	}
	defer rows.Close()
	out := []ActivityItem{}
	for rows.Next() {
		it := ActivityItem{Source: "m", Kind: "meeting"}
		if err := rows.Scan(&it.At); err != nil {
			return nil, wrapErr("scan activity meeting", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// activityGaps: which sources are read for this member and what is not.
func (s *SQLiteStore) activityGaps(ctx context.Context, m Member) (ActivitySources, []string, error) {
	slack, err := s.SlackSettings(ctx)
	if err != nil {
		return ActivitySources{}, nil, err
	}
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return ActivitySources{}, nil, err
	}
	example, err := exampleSlackRead(ctx, s.db)
	if err != nil {
		return ActivitySources{}, nil, err
	}
	src := ActivitySources{
		Slack:     (slack.Enabled || example) && m.SlackName != nil && validSlackUserID(*m.SlackName),
		GitHub:    set.GitHubOn() && m.GitHubLogin != nil,
		GitLab:    set.GitLabOn() && m.GitLabAccount != nil,
		Bitbucket: set.BitbucketOn() && m.BitbucketAccount != nil,
		Jira:      set.JiraOn() && m.JiraAccount != nil && !strings.Contains(*m.JiraAccount, "@"),
	}
	gaps := []string{"dm"}
	add := func(cond bool, code string) {
		if cond {
			gaps = append(gaps, code)
		}
	}
	add(!src.Slack, "slack_off")
	add(!set.CodeOn(), "github_off") // 코드 호스트가 하나도 연결 안 됨
	add(set.GitHubOn() && !src.GitHub, "github_account")
	add(set.GitLabOn() && !src.GitLab, "gitlab_account")
	add(set.BitbucketOn() && !src.Bitbucket, "bitbucket_account")
	add(!set.JiraOn(), "jira_off")
	add(set.JiraOn() && !src.Jira, "jira_account")
	return src, append(gaps, "others"), nil
}

func nullable(v sql.NullString) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	return &v.String
}

// snip: the first n characters on one line.
func snip(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}
