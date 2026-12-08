package store

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// 수집기 활동(④) → 약속 따라가기(⑥). ReceiveActivity 가 받은 활동마다 부른다(되긁기·정기 수집 모두).
//
//   - 그 팀원의 약속만 움직인다(LinkUpdate.MemberID).
//   - GitHub: 그 팀원이 올린 PR 의 줄(pr_opened·pr_merged·pr_closed)만. 리뷰한 PR·리뷰 요청은 남의 PR 이라
//     번호가 같아도 이 팀원의 약속이 아니다. 줄의 state 는 읽은 때의 PR 상태(open|merged|closed).
//     약속 키는 'owner/repo#N'(저장소까지) — 그 저장소의 #N 만 맞는다. 저장소 없는 '#N'(예전 키, 또는 저장소를 아직
//     모르는 팀원)은 어느 저장소의 #N 에나 맞는다. GitLab·Bitbucket(027)은 호스트를 앞에 붙인다: 'gl:group/project#N'
//     (MR !N), 'bb:workspace/repo#N'. GitHub 은 붙이지 않는다(예전 키 그대로, 'gh:' 로 적어도 떼고 저장).
//   - Jira: 수집기가 상태 분류(statusCategory → todo|wip|done)를 함께 보낸 줄만. 상태 이름("진행 중"·"In Review")은
//     사이트마다 달라 대조하지 않는다. 분류가 없는 줄(이전 수집기)은 따라가지 않는다.
//
// 한 번에 같은 키(저장소 포함)가 여러 줄이면 가장 늦은 줄의 상태를 쓴다.

var githubAuthored = map[string]bool{"pr_opened": true, "pr_merged": true, "pr_closed": true}
var githubLinkStates = map[string]bool{"open": true, "merged": true, "closed": true}

// JiraCategories maps Jira's statusCategory.key to the state a promise follows.
var JiraCategories = map[string]string{"new": "todo", "indeterminate": "wip", "done": "done"}

// prLinkPattern: '#N' or '[gh:|gl:|bb:]place#N' (GitLab also 'place!N'), lower case as the collector reports places.
var prLinkPattern = regexp.MustCompile(`^(?:(gh:|gl:|bb:)?([a-z0-9~][a-z0-9._/~-]{0,254}))?([#!])([0-9]{1,9})$`)

var (
	githubPRPath    = regexp.MustCompile(`^/([a-z0-9][a-z0-9._-]*/[a-z0-9._-]+)/pull/([0-9]{1,9})(?:/.*)?$`)
	gitlabMRPath    = regexp.MustCompile(`^/([a-z0-9][a-z0-9._/-]*)/-/merge_requests/([0-9]{1,9})(?:/.*)?$`)
	bitbucketPRPath = regexp.MustCompile(`^/([a-z0-9~][a-z0-9._-]*/[a-z0-9._-]+)/pull-requests/([0-9]{1,9})(?:/.*)?$`)
	bitbucketDCPath = regexp.MustCompile(`^/projects/([a-z0-9~][a-z0-9._-]*)/repos/([a-z0-9._-]+)/pull-requests/([0-9]{1,9})(?:/.*)?$`)
)

// ParsePRLink reads a PR/MR link as the lead wrote it (lower-cased) — '#N', 'owner/repo#N', 'gl:group/project!N',
// 'bb:workspace/repo#N' or the PR/MR address on github.com·gitlab.com·bitbucket.org or the self-hosted host
// of the settings — into the stored key ('#N', 'owner/repo#N', 'gl:…#N', 'bb:…#N'). ok=false: not a PR link.
func ParsePRLink(raw string, set ActivitySettings) (string, bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") || strings.Contains(raw, ".") && strings.Contains(raw, "/") && !strings.ContainsAny(raw, "#!") {
		return parsePRAddress(raw, set)
	}
	m := prLinkPattern.FindStringSubmatch(raw)
	if m == nil {
		return "", false
	}
	prefix, place, mark, number := m[1], m[2], m[3], m[4]
	if place == "" {
		return "#" + number, true
	}
	if prefix == "" && mark == "!" {
		prefix = "gl:"
	}
	kind := map[string]string{"": HostGitHub, "gh:": HostGitHub, "gl:": HostGitLab, "bb:": HostBitbucket}[prefix]
	if mark == "!" && kind != HostGitLab || !validPRPlace(kind, place) {
		return "", false
	}
	return HostKeyPrefix(kind) + place + "#" + number, true
}

func validPRPlace(kind, place string) bool {
	switch kind {
	case HostGitLab:
		return ValidGitLabProject(place)
	case HostBitbucket:
		return ValidBitbucketRepo(place)
	}
	return ValidCXRepo(place)
}

func parsePRAddress(raw string, set ActivitySettings) (string, bool) {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return "", false
	}
	host := strings.TrimPrefix(u.Host, "www.")
	path := u.Path
	for _, kind := range CodeHostKinds {
		cloud := map[string]string{HostGitHub: "github.com", HostGitLab: "gitlab.com", HostBitbucket: "bitbucket.org"}[kind]
		if host != cloud && host != set.WebHost(kind) {
			continue
		}
		place, number := "", ""
		switch kind {
		case HostGitHub:
			if m := githubPRPath.FindStringSubmatch(path); m != nil {
				place, number = m[1], m[2]
			}
		case HostGitLab:
			if m := gitlabMRPath.FindStringSubmatch(path); m != nil {
				place, number = m[1], m[2]
			}
		case HostBitbucket:
			if m := bitbucketDCPath.FindStringSubmatch(path); m != nil {
				place, number = m[1]+"/"+m[2], m[3]
			} else if m := bitbucketPRPath.FindStringSubmatch(path); m != nil {
				place, number = m[1], m[2]
			}
		}
		if place != "" && validPRPlace(kind, place) {
			return HostKeyPrefix(kind) + place + "#" + number, true
		}
	}
	return "", false
}

func jiraLinkState(category string) bool {
	return category == "todo" || category == "wip" || category == "done"
}

// SplitPRKey splits a promise PR key into its repository ("" for a bare '#N') and '#N'.
func SplitPRKey(key string) (repo, number string) {
	i := strings.LastIndexByte(key, '#')
	if i < 0 {
		return "", key
	}
	return key[:i], key[i:]
}

// linkUpdatesFrom picks, per key, the latest followable state among one member's kept events.
func linkUpdatesFrom(memberID, source string, events []ActivityIncoming) []LinkUpdate {
	type seen struct {
		update LinkUpdate
		at     time.Time
	}
	latest := map[string]seen{}
	order := []string{}
	for _, e := range events {
		u := LinkUpdate{MemberID: memberID, Source: source, Key: e.Key}
		switch {
		case source == LinkGitHub && githubAuthored[e.Kind] && githubLinkStates[e.State]:
			u.State, u.Repo = e.State, HostKeyPrefix(EventHost(e.Host))+e.Place
		case source == LinkJira && jiraLinkState(e.Category):
			u.State = e.Category
		default:
			continue
		}
		at, _ := time.Parse(time.RFC3339, e.At)
		id := u.Repo + u.Key
		prev, ok := latest[id]
		if !ok {
			order = append(order, id)
		}
		if !ok || !at.Before(prev.at) {
			latest[id] = seen{update: u, at: at}
		}
	}
	out := make([]LinkUpdate, 0, len(order))
	for _, id := range order {
		out = append(out, latest[id].update)
	}
	return out
}

// PromiseRepos are the repositories a member's '#N' can mean: where they opened PRs (④ activity),
// plus the reading scope when it names only single repositories. Sorted, lower case.
func (s *SQLiteStore) PromiseRepos(ctx context.Context, memberID string) ([]string, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	return promiseRepos(ctx, s.db, memberID)
}

func promiseRepos(ctx context.Context, q queryer, memberID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT COALESCE(host, ''), place FROM activity_events
		WHERE member_id = ? AND source = 'g' AND kind IN ('pr_opened', 'pr_merged', 'pr_closed') AND place IS NOT NULL`, memberID)
	if err != nil {
		return nil, fmt.Errorf("promise repos: %w", err)
	}
	defer rows.Close()
	repos := []string{}
	for rows.Next() {
		var host, place string
		if err := rows.Scan(&host, &place); err != nil {
			return nil, fmt.Errorf("promise repos: %w", err)
		}
		if p := HostKeyPrefix(EventHost(host)) + place; !slices.Contains(repos, p) {
			repos = append(repos, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("promise repos: %w", err)
	}
	set, err := readActivitySettings(ctx, q)
	if err != nil {
		return nil, err
	}
	// 읽는 범위가 저장소로만 적혀 있으면 그게 전부라 더한다. 조직째('acme-pay')가 끼어 있으면 저장소를 다 알 수 없어
	// 그 팀원이 PR 을 올린 저장소만 쓴다(남의 저장소 하나로 잘못 채우지 않게). GitLab 범위는 그룹인지 프로젝트인지
	// 경로로 알 수 없어, GitLab 이 켜져 있으면 범위로는 더하지 않는다.
	repoOnly := func(scope []string) bool {
		return !slices.ContainsFunc(scope, func(s string) bool { return !strings.Contains(s, "/") })
	}
	if set.CodeOn() && !set.GitLabOn() && repoOnly(set.GitHubScope) && repoOnly(set.BitbucketScope) {
		for kind, scope := range map[string][]string{HostGitHub: set.GitHubScope, HostBitbucket: set.BitbucketScope} {
			for _, s := range scope {
				if p := HostKeyPrefix(kind) + s; !slices.Contains(repos, p) {
					repos = append(repos, p)
				}
			}
		}
	}
	slices.Sort(repos)
	return repos, nil
}

// resolvePRKey reads the lead's link (ParsePRLink) and keeps a key with its repository; a bare '#N' is
// filled when the member has one repository, the lead picks one when there are several (promise.pick_repo),
// and with none it stays '#N' (any repository).
func resolvePRKey(ctx context.Context, q queryer, memberID, raw string) (string, error) {
	set, err := readActivitySettings(ctx, q)
	if err != nil {
		return "", err
	}
	key, ok := ParsePRLink(raw, set)
	if !ok {
		return "", invalid("promise.bad_link")
	}
	if key[0] != '#' {
		return key, nil
	}
	repos, err := promiseRepos(ctx, q, memberID)
	if err != nil {
		return "", err
	}
	switch len(repos) {
	case 0:
		return key, nil
	case 1:
		return repos[0] + key, nil
	}
	return "", invalid("promise.pick_repo")
}
