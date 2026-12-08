package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// GitHub·Jira 활동(024, v5 ④). 맥 수집기가 리드의 토큰으로 읽고 메타데이터만 올린다.
// 읽는 범위(GitHub 조직·저장소, Jira 사이트·프로젝트)는 연결 화면에서 정하고, 그 밖의 업로드는 받지 않는다.
// GitHub: PR 을 열고·머지하고·닫은 것, 리뷰한 것, 리뷰 요청 받은 것(번호·제목·상태·시각·링크).
// Jira: 맡은 이슈와 상태 변화(키·제목·상태·시각·링크). 코드·diff·본문·댓글·첨부는 계약에 칸이 없다.

const (
	settingGitHubScope  = "activity_github_scope"  // JSON ["owner", "owner/repo"]
	settingJiraSite     = "activity_jira_site"     // "team.atlassian.net"
	settingJiraProjects = "activity_jira_projects" // JSON ["PAY"] — 비면 맡은 이슈 전부
	// TuningActivity is the tuning_log target of every change of the reading scope.
	TuningActivity = "activity_sources"
)

// [제안값] 되긁기 56일(8주 — 설계 결정 2026-12-03, '요즘 변화'의 기준을 첫날부터 만든다), 평소 수집은 마지막으로 읽은 때 하루 전부터(처음이면 7일),
// 같은 팀원은 3시간에 한 번(GitHub 검색 한도 분당 30회 — 팀원 10명 × 3번), 범위 10개, 한 번에 500건.
const (
	BackfillDays          = 56
	ActivityFirstDays     = 7
	ActivityInterval      = 3 * time.Hour
	ActivityMaxScope      = 10
	ActivityMaxUpload     = 500
	activityMaxTitle      = 300
	activityMaxURL        = 500
	activityOverlapPeriod = 24 * time.Hour
)

var (
	githubScopePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}(/[a-z0-9._-]{1,100})?$`)
	githubLoginPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,37}[a-z0-9])?$`)
	jiraSitePattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}\.atlassian\.net$`)
	jiraProjectPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,19}$`)
	jiraAccountPattern = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,128}$`)
	jiraKeyPattern     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,19}-[0-9]{1,9}$`)
	githubKeyPattern   = regexp.MustCompile(`^#[0-9]{1,9}$`)
)

// ValidGitHubScope: an owner (조직·사용자) or owner/repo, lower case.
func ValidGitHubScope(s string) bool {
	return githubScopePattern.MatchString(s) && !strings.Contains(s, "..")
}

// ValidJiraSite: a Jira Cloud site name (only *.atlassian.net — the collector calls nothing else).
func ValidJiraSite(s string) bool { return jiraSitePattern.MatchString(s) }

// ValidJiraProject: a Jira project key (PAY).
func ValidJiraProject(s string) bool { return jiraProjectPattern.MatchString(s) }

// ValidJiraAccountID: an Atlassian accountId (safe inside a JQL string).
func ValidJiraAccountID(s string) bool { return jiraAccountPattern.MatchString(s) }

// ValidJiraAccount: an accountId or an e-mail the collector resolves.
func ValidJiraAccount(s string) bool { return ValidJiraAccountID(s) || ValidCalendarEmail(s) }

// ActivitySettings is 연결 › GitHub·Jira: what the collector may read. Empty = that source is off.
// Code hosts (027): GitHubHost·GitLabHost·BitbucketHost are self-hosted host names ("" = the cloud).
// A PUT without a field keeps its stored value (the handler decodes over the current settings).
type ActivitySettings struct {
	GitHubScope    []string `json:"githubScope"`
	GitHubHost     string   `json:"githubHost"`
	GitLabScope    []string `json:"gitlabScope"`
	GitLabHost     string   `json:"gitlabHost"`
	BitbucketScope []string `json:"bitbucketScope"`
	BitbucketHost  string   `json:"bitbucketHost"`
	JiraSite       string   `json:"jiraSite"`
	JiraProjects   []string `json:"jiraProjects"`
}

// GitHubOn / JiraOn: the source has a reading scope.
func (v ActivitySettings) GitHubOn() bool { return len(v.GitHubScope) > 0 }
func (v ActivitySettings) JiraOn() bool   { return v.JiraSite != "" }

// ActivitySettings reads the reading scope (all off when unset).
func (s *SQLiteStore) ActivitySettings(ctx context.Context) (ActivitySettings, error) {
	return readActivitySettings(ctx, s.db)
}

func readActivitySettings(ctx context.Context, q queryer) (ActivitySettings, error) {
	out := ActivitySettings{GitHubScope: []string{}, GitLabScope: []string{}, BitbucketScope: []string{}, JiraProjects: []string{}}
	for key, dst := range map[string]*string{settingJiraSite: &out.JiraSite, settingGitHubHost: &out.GitHubHost,
		settingGitLabHost: &out.GitLabHost, settingBitbucketHost: &out.BitbucketHost} {
		v, _, err := getSetting(ctx, q, key)
		if err != nil {
			return out, err
		}
		*dst = v
	}
	for key, dst := range map[string]*[]string{settingGitHubScope: &out.GitHubScope, settingJiraProjects: &out.JiraProjects,
		settingGitLabScope: &out.GitLabScope, settingBitbucketScope: &out.BitbucketScope} {
		v, ok, err := getSetting(ctx, q, key)
		if err != nil {
			return out, err
		}
		var list []string
		if ok && json.Unmarshal([]byte(v), &list) == nil && list != nil {
			*dst = list
		}
	}
	return out, nil
}

// NormalizeActivitySettings trims, lower-cases the code hosts and the site, upper-cases projects and drops repeats.
func NormalizeActivitySettings(v ActivitySettings) ActivitySettings {
	v.GitHubHost = normalizeHostName(v.GitHubHost, "github.com")
	v.GitLabHost = normalizeHostName(v.GitLabHost, "gitlab.com")
	v.BitbucketHost = normalizeHostName(v.BitbucketHost, "bitbucket.org")
	v.GitHubScope = uniqueTrimmed(v.GitHubScope, func(s string) string { return normalizeScopeEntry(s, v.WebHost(HostGitHub)) })
	v.GitLabScope = uniqueTrimmed(v.GitLabScope, func(s string) string { return normalizeScopeEntry(s, v.WebHost(HostGitLab)) })
	v.BitbucketScope = uniqueTrimmed(v.BitbucketScope, func(s string) string { return normalizeScopeEntry(s, v.WebHost(HostBitbucket)) })
	v.JiraProjects = uniqueTrimmed(v.JiraProjects, strings.ToUpper)
	site := strings.ToLower(strings.TrimSpace(v.JiraSite))
	site = strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://")
	v.JiraSite = strings.TrimSuffix(site, "/")
	return v
}

func validActivitySettings(v ActivitySettings) error {
	if len(v.GitHubScope) > ActivityMaxScope || len(v.GitLabScope) > ActivityMaxScope || len(v.BitbucketScope) > ActivityMaxScope ||
		len(v.JiraProjects) > ActivityMaxScope {
		return invalid("activity.too_many", i18n.P("max", ActivityMaxScope))
	}
	for _, g := range v.GitHubScope {
		if !ValidGitHubScope(g) {
			return invalid("activity.bad_github_scope", i18n.P("scope", g))
		}
	}
	for _, g := range v.GitLabScope {
		if !ValidGitLabScope(g) {
			return invalid("activity.bad_gitlab_scope", i18n.P("scope", g))
		}
	}
	for _, g := range v.BitbucketScope {
		if !ValidBitbucketScope(g) {
			return invalid("activity.bad_bitbucket_scope", i18n.P("scope", g))
		}
	}
	for _, h := range []string{v.GitHubHost, v.GitLabHost, v.BitbucketHost} {
		if h != "" && !ValidHostName(h) {
			return invalid("activity.bad_host", i18n.P("host", h))
		}
	}
	if v.JiraSite != "" && !ValidJiraSite(v.JiraSite) {
		return invalid("activity.bad_jira_site")
	}
	if v.JiraSite == "" && len(v.JiraProjects) > 0 {
		return invalid("activity.jira_site_required")
	}
	for _, p := range v.JiraProjects {
		if !ValidJiraProject(p) {
			return invalid("activity.bad_jira_project", i18n.P("project", p))
		}
	}
	return nil
}

// SetActivitySettings validates and stores the reading scope and logs the change.
// Narrowing it does not delete what was read; turning a source off (empty) does.
func (s *SQLiteStore) SetActivitySettings(ctx context.Context, next ActivitySettings) (ActivitySettings, error) {
	next = NormalizeActivitySettings(next)
	if err := validActivitySettings(next); err != nil {
		return ActivitySettings{}, err
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := readActivitySettings(ctx, tx)
		if err != nil {
			return err
		}
		list := func(v []string) string { b, _ := json.Marshal(v); return string(b) }
		for key, v := range map[string]string{settingGitHubScope: list(next.GitHubScope), settingGitHubHost: next.GitHubHost,
			settingGitLabScope: list(next.GitLabScope), settingGitLabHost: next.GitLabHost,
			settingBitbucketScope: list(next.BitbucketScope), settingBitbucketHost: next.BitbucketHost,
			settingJiraSite: next.JiraSite, settingJiraProjects: list(next.JiraProjects)} {
			if err := putSetting(ctx, tx, key, v); err != nil {
				return err
			}
		}
		// 끈 코드 호스트(또는 주소를 바꾼 호스트)의 활동은 지운다 — 다른 호스트의 것은 둔다.
		for _, kind := range CodeHostKinds {
			if next.hostOn(kind) && next.WebHost(kind) == before.WebHost(kind) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM activity_events WHERE source = 'g' AND COALESCE(host, 'github') = ?`, kind); err != nil {
				return wrapErr("activity off", err)
			}
		}
		for src, off := range map[string]bool{"g": !next.CodeOn(), "j": !next.JiraOn()} {
			if off {
				if _, err := tx.ExecContext(ctx, `DELETE FROM activity_events WHERE source = ?`, src); err != nil {
					return wrapErr("activity off", err)
				}
				if _, err := tx.ExecContext(ctx, `DELETE FROM activity_sync WHERE source = ?`, src); err != nil {
					return wrapErr("activity off", err)
				}
			}
		}
		if err := markReadSince(ctx, tx, before, next, formatTime(s.now())); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, TuningActivity, before, next, "")
	})
	if err != nil {
		return ActivitySettings{}, err
	}
	return s.ActivitySettings(ctx)
}

// ActivityTarget is one member the collector reads from one source: who and
// since when. Account is the GitHub login or Jira accountId; when the member
// has none yet, Email (their own or the Slack directory's) lets the collector
// look it up and send it back (Resolved). Accounts (code hosts, 027) holds the
// member's GitLab username and Bitbucket account by kind.
type ActivityTarget struct {
	MemberID string            `json:"memberId"`
	Account  string            `json:"account,omitempty"`
	Accounts map[string]string `json:"accounts,omitempty"`
	Email    string            `json:"email,omitempty"`
	Since    string            `json:"since"` // YYYY-MM-DD (Asia/Seoul), the first day to read
	Backfill bool              `json:"backfill,omitempty"`
}

// ActivityTargets is GET /v1/collect/activity/targets. A nil source is switched off.
// Code (027) lists every code host that is on; collectors before 027 read only GitHub,
// which is listed only for github.com (a GitHub Enterprise host is for new collectors only).
type ActivityTargets struct {
	GitHub *GitHubTargets `json:"github"`
	Code   *CodeTargets   `json:"code,omitempty"`
	Jira   *JiraTargets   `json:"jira"`
	// Catalog (031): code hosts whose list of owners·repositories·accounts the collector should read now.
	Catalog []CatalogTarget `json:"catalog,omitempty"`
}

// CodeTargets: the code hosts that are on and the members (source 'g').
type CodeTargets struct {
	Hosts   []CodeHost       `json:"hosts"`
	Members []ActivityTarget `json:"members"`
	// ErrorList (033): this server takes ActivityUpload.Errors — every failed host's code, not only the first.
	ErrorList bool `json:"errorList,omitempty"`
}

// GitHubTargets: the reading scope (owners or owner/repo) and the members.
type GitHubTargets struct {
	Scope   []string         `json:"scope"`
	Members []ActivityTarget `json:"members"`
}

// JiraTargets: the site, the projects (empty = every project) and the members.
type JiraTargets struct {
	Site     string           `json:"site"`
	Projects []string         `json:"projects"`
	Members  []ActivityTarget `json:"members"`
}

// Empty: nothing to read.
func (t ActivityTargets) Empty() bool {
	return (t.GitHub == nil || len(t.GitHub.Members) == 0) && (t.Code == nil || len(t.Code.Members) == 0) && (t.Jira == nil || len(t.Jira.Members) == 0) &&
		len(t.Catalog) == 0
}

type activityMember struct {
	id, github, jira, email string
	gitlab, bitbucket       string
	synced                  map[string]time.Time
	backfill                map[string]bool
}

// ActivityTargets lists who to read. backfillOnly (the collector's short check)
// lists only members whose 56-day backfill of that source is waiting; the
// regular run also lists the others not read within ActivityInterval.
func (s *SQLiteStore) ActivityTargets(ctx context.Context, backfillOnly bool) (ActivityTargets, error) {
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return ActivityTargets{}, err
	}
	members, err := activityMembers(ctx, s.db)
	if err != nil {
		return ActivityTargets{}, err
	}
	now := s.now()
	out := ActivityTargets{}
	if set.CodeOn() {
		out.Code = &CodeTargets{Hosts: set.CodeHosts(), Members: activityTargetsFor(members, "g", now, backfillOnly), ErrorList: true}
	}
	if set.GitHubOn() && set.GitHubHost == "" {
		gh := []ActivityTarget{}
		for _, t := range out.Code.Members {
			if t.Account != "" || t.Email != "" {
				gh = append(gh, ActivityTarget{MemberID: t.MemberID, Account: t.Account, Email: t.Email, Since: t.Since, Backfill: t.Backfill})
			}
		}
		out.GitHub = &GitHubTargets{Scope: set.GitHubScope, Members: gh}
	}
	if set.JiraOn() {
		out.Jira = &JiraTargets{Site: set.JiraSite, Projects: set.JiraProjects, Members: activityTargetsFor(members, "j", now, backfillOnly)}
	}
	if out.Catalog, err = s.catalogTargets(ctx, set); err != nil {
		return ActivityTargets{}, err
	}
	return out, nil
}

func activityTargetsFor(members []activityMember, src string, now time.Time, backfillOnly bool) []ActivityTarget {
	out := []ActivityTarget{}
	for _, m := range members {
		account := m.github
		if src == "j" {
			account = m.jira
			if strings.Contains(account, "@") { // 이메일이면 수집기가 accountId 로 바꾼다
				account = ""
			}
		}
		email := m.email
		if src == "j" && strings.Contains(m.jira, "@") {
			email = m.jira
		}
		accounts := map[string]string{}
		if src == "g" {
			for kind, v := range map[string]string{HostGitLab: m.gitlab, HostBitbucket: m.bitbucket} {
				if v != "" {
					accounts[kind] = v
				}
			}
		}
		if account == "" && email == "" && len(accounts) == 0 {
			continue
		}
		t := ActivityTarget{MemberID: m.id, Account: account, Email: email}
		if len(accounts) > 0 {
			t.Accounts = accounts
		}
		if account != "" && (src == "j" || len(accounts) == 2) { // 계정을 다 알면 이메일은 보내지 않는다
			t.Email = ""
		}
		last, synced := m.synced[src]
		switch {
		case m.backfill[src]:
			t.Backfill = true
			t.Since = seoulDay(now.AddDate(0, 0, -BackfillDays))
		case backfillOnly || synced && now.Sub(last) < ActivityInterval:
			continue
		case synced:
			t.Since = seoulDay(last.Add(-activityOverlapPeriod))
		default:
			t.Since = seoulDay(now.AddDate(0, 0, -ActivityFirstDays))
		}
		out = append(out, t)
	}
	return out
}

// activityMembers are the active members with their accounts, the e-mail to
// look one up with, when each source was last read and which backfills wait.
func activityMembers(ctx context.Context, q queryer) ([]activityMember, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id, COALESCE(m.github_login, ''), COALESCE(TRIM(m.jira_account), ''),
			COALESCE(m.gitlab_account, ''), COALESCE(m.bitbucket_account, ''),
			COALESCE(m.calendar_email, LOWER(TRIM(p.email)), ''),
			COALESCE((SELECT synced_at FROM activity_sync WHERE member_id = m.id AND source = 'g'), ''),
			COALESCE((SELECT synced_at FROM activity_sync WHERE member_id = m.id AND source = 'j'), ''),
			COALESCE(b.github_state, ''), COALESCE(b.jira_state, '')
		FROM members m LEFT JOIN slack_people p ON p.id = TRIM(m.slack_name) LEFT JOIN backfill_requests b ON b.member_id = m.id
		WHERE m.archived_at IS NULL ORDER BY m.display_name, m.id`)
	if err != nil {
		return nil, wrapErr("activity members", err)
	}
	defer rows.Close()
	out := []activityMember{}
	for rows.Next() {
		var m activityMember
		var gSync, jSync, gState, jState string
		if err := rows.Scan(&m.id, &m.github, &m.jira, &m.gitlab, &m.bitbucket, &m.email, &gSync, &jSync, &gState, &jState); err != nil {
			return nil, wrapErr("scan activity member", err)
		}
		m.synced = map[string]time.Time{}
		for src, v := range map[string]string{"g": gSync, "j": jSync} {
			if t, err := time.Parse(TimeLayout, v); err == nil {
				m.synced[src] = t
			}
		}
		m.backfill = map[string]bool{"g": waiting(gState), "j": waiting(jState)}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ActivityIncoming is one event as the collector sends it (metadata only).
type ActivityIncoming struct {
	ExtID string `json:"extId"`
	Kind  string `json:"kind"`
	Key   string `json:"key"`
	Title string `json:"title"`
	State string `json:"state"`
	Place string `json:"place"`
	At    string `json:"at"` // RFC 3339
	URL   string `json:"url"`
	// Category: Jira only — the status category as todo|wip|done (statusCategory.key). Promises follow it (promise_links.go).
	Category string `json:"category,omitempty"`
	// Host: code hosts only (027) — "" or github | gitlab | bitbucket. Key is '#N' on every host (a GitLab MR's iid too).
	Host string `json:"host,omitempty"`
}

// ActivityUpload is POST /v1/collect/activity/events: one member, one source.
// Error (a collector error code) closes that member's read as failed; the events
// sent with it are still kept (code hosts: one host failed, the others were read).
// Resolved is the GitHub login or Jira accountId found from the target's e-mail,
// ResolvedAccounts the GitLab username or Bitbucket account by kind (027).
// Errors (033) are every host's code when more than one code host failed in one run; Error is then the
// first of them. A collector sends Errors only to a server that says so (CodeTargets.ErrorList) —
// an older server rejects unknown fields. Without Errors, Error alone is the run's code (older collectors).
type ActivityUpload struct {
	MemberID         string             `json:"memberId"`
	Source           string             `json:"source"` // g | j
	Events           []ActivityIncoming `json:"events"`
	Error            string             `json:"error"`
	Errors           []string           `json:"errors,omitempty"`
	Resolved         string             `json:"resolved"`
	ResolvedAccounts map[string]string  `json:"resolvedAccounts,omitempty"`
}

// ActivityReceipt is what was kept.
type ActivityReceipt struct {
	Kept    int `json:"kept"`
	Dropped int `json:"dropped"`
}

// ActivityErrors are the codes a collector may report; anything else is "collector_error".
var ActivityErrors = map[string]bool{
	"github_auth": true, "github_rate_limited": true, "github_not_found": true, "github_error": true,
	"gitlab_auth": true, "gitlab_rate_limited": true, "gitlab_not_found": true, "gitlab_error": true,
	"bitbucket_auth": true, "bitbucket_rate_limited": true, "bitbucket_not_found": true, "bitbucket_error": true,
	"jira_auth": true, "jira_rate_limited": true, "jira_not_found": true, "jira_error": true,
	"account_not_found": true, "collector_error": true,
}

var (
	// ErrActivityOff: the source has no reading scope (409).
	ErrActivityOff = errors.New("store: activity source is switched off")
	// ErrActivityNotTarget: an upload for an unknown or archived member, or too many events (400).
	ErrActivityNotTarget = errors.New("store: not an activity target")
)

var activityKinds = map[string][]string{
	"g": {"pr_opened", "pr_merged", "pr_closed", "review", "review_requested"},
	"j": {"assigned", "status"},
}

// ReceiveActivity stores one member's events of one source (again = same
// row, updated; a review keeps the time first seen — GitHub search gives
// only the PR's last update), records the read time, saves a looked-up account and closes
// the waiting backfill of that source. Events outside the reading scope, the
// kinds, the shape or the last BackfillDays+1 days are dropped.
func (s *SQLiteStore) ReceiveActivity(ctx context.Context, up ActivityUpload) (ActivityReceipt, error) {
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return ActivityReceipt{}, err
	}
	if up.Source != "g" && up.Source != "j" {
		return ActivityReceipt{}, ErrActivityNotTarget
	}
	if up.Source == "g" && !set.CodeOn() || up.Source == "j" && !set.JiraOn() {
		return ActivityReceipt{}, ErrActivityOff
	}
	if len(up.Events) > ActivityMaxUpload {
		return ActivityReceipt{}, ErrActivityNotTarget
	}
	now := s.now()
	rec := ActivityReceipt{}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := activeMember(ctx, tx, up.MemberID); err != nil {
			return err
		}
		codes := uploadCodes(up)
		{
			kept := make([]ActivityIncoming, 0, len(up.Events))
			for _, e := range up.Events {
				if !validActivityEvent(up.Source, e, set, now) {
					rec.Dropped++
					continue
				}
				if err := upsertActivity(ctx, tx, up.MemberID, up.Source, e, now); err != nil {
					return err
				}
				kept = append(kept, e)
				rec.Kept++
			}
			if _, err := applyLinkStates(ctx, tx, linkUpdatesFrom(up.MemberID, up.Source, kept), now); err != nil {
				return err
			}
			if err := saveResolved(ctx, tx, up, now); err != nil {
				return err
			}
		}
		if err := markSynced(ctx, tx, up.MemberID, up.Source, codes, now); err != nil {
			return err
		}
		first := ""
		if len(codes) > 0 {
			first = codes[0]
		}
		return closeBackfillSource(ctx, tx, up.MemberID, up.Source, first, now)
	})
	return rec, err
}

func activeMember(ctx context.Context, q queryer, id string) error {
	var archived sql.NullString
	err := q.QueryRowContext(ctx, `SELECT archived_at FROM members WHERE id = ?`, id).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) || archived.Valid {
		return ErrActivityNotTarget
	}
	return wrapErr("activity member", err)
}

func validActivityEvent(src string, e ActivityIncoming, set ActivitySettings, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, e.At)
	if err != nil || at.Before(now.AddDate(0, 0, -(BackfillDays+1))) || at.After(now.Add(24*time.Hour)) {
		return false
	}
	if !slices.Contains(activityKinds[src], e.Kind) || e.ExtID == "" || len(e.ExtID) > 400 ||
		strings.TrimSpace(e.Title) == "" || len(e.Title) > activityMaxTitle || len(e.State) > 60 || len(e.URL) > activityMaxURL {
		return false
	}
	if src == "g" {
		kind := EventHost(e.Host)
		return set.hostOn(kind) && githubKeyPattern.MatchString(e.Key) && validCodePlace(kind, e.Place, set) && validLink(e.URL, set.WebHost(kind))
	}
	project, _, _ := strings.Cut(e.Key, "-")
	return jiraKeyPattern.MatchString(e.Key) && e.Place == project &&
		(len(set.JiraProjects) == 0 || slices.Contains(set.JiraProjects, project)) && validLink(e.URL, set.JiraSite)
}

// inGitHubScope: owner/repo inside one of the scope entries (an owner or that repo).
func inGitHubScope(repo string, scope []string) bool {
	if !ValidCXRepo(repo) {
		return false
	}
	owner, _, _ := strings.Cut(repo, "/")
	return slices.Contains(scope, repo) || slices.Contains(scope, owner)
}

// validLink: empty, or https on exactly that host.
func validLink(raw, host string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, host) && u.User == nil
}

func upsertActivity(ctx context.Context, tx *sql.Tx, memberID, src string, e ActivityIncoming, now time.Time) error {
	at, _ := time.Parse(time.RFC3339, e.At)
	ts := formatTime(now)
	_, err := tx.ExecContext(ctx, `INSERT INTO activity_events
			(id, member_id, source, kind, ext_key, title, state, place, at, url, ext_id, host, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, NULLIF(?, ''), ?, ?, ?, ?)
		ON CONFLICT (member_id, source, ext_id) DO UPDATE SET kind = excluded.kind, ext_key = excluded.ext_key, host = excluded.host,
			title = excluded.title, state = excluded.state, place = excluded.place, url = excluded.url,
			at = CASE WHEN activity_events.kind IN ('review', 'review_requested') THEN activity_events.at ELSE excluded.at END,
			updated_at = excluded.updated_at`,
		NewID(now), memberID, src, e.Kind, e.Key, strings.TrimSpace(e.Title), e.State, e.Place, formatTime(at), e.URL, e.ExtID, storedHost(src, e.Host), ts, ts)
	return wrapErr("save activity", err)
}

// saveResolved keeps an account the collector found from the e-mail, only
// where the member has none (GitHub) or only an e-mail (Jira), and only a
// GitHub login no other member has.
func saveResolved(ctx context.Context, tx *sql.Tx, up ActivityUpload, now time.Time) error {
	if up.Source == "g" {
		if err := saveResolvedAccounts(ctx, tx, up, now); err != nil {
			return err
		}
	}
	v := strings.TrimSpace(up.Resolved)
	if v == "" {
		return nil
	}
	ts := formatTime(now)
	if up.Source == "g" {
		v = strings.ToLower(v)
		if !githubLoginPattern.MatchString(v) {
			return nil
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET github_login = ?, updated_at = ? WHERE id = ? AND github_login IS NULL
			AND NOT EXISTS (SELECT 1 FROM members o WHERE o.github_login = ?)`, v, ts, up.MemberID, v)
		return wrapErr("save github login", err)
	}
	if !ValidJiraAccountID(v) {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE members SET jira_account = ?, updated_at = ? WHERE id = ?
		AND (jira_account IS NULL OR jira_account LIKE '%@%')`, v, ts, up.MemberID)
	return wrapErr("save jira account", err)
}

// maxUploadCodes bounds the codes kept from one upload (four sources' kinds fit with room).
const maxUploadCodes = 8

// uploadCodes: the upload's error codes in order, unknown ones as collector_error, each once.
// Errors (033) wins over Error; an older collector sends only Error.
func uploadCodes(up ActivityUpload) []string {
	in := up.Errors
	if len(in) == 0 && up.Error != "" {
		in = []string{up.Error}
	}
	out := []string{}
	for _, c := range in {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !ActivityErrors[c] {
			c = "collector_error"
		}
		if !slices.Contains(out, c) && len(out) < maxUploadCodes {
			out = append(out, c)
		}
	}
	return out
}

// readKinds: the sources one activity_sync row covers — <kind>_read_at columns (033).
func readKinds(src string) []string {
	if src == "j" {
		return []string{"jira"}
	}
	return CodeHostKinds
}

// markSynced records the run (time and codes) and, for each source of the row the codes do not fail,
// the time it was last read; a source that failed keeps its earlier read time (033).
func markSynced(ctx context.Context, tx *sql.Tx, memberID, src string, codes []string, now time.Time) error {
	ts := formatTime(now)
	read := map[string]any{}
	for _, kind := range readKinds(src) {
		if !failedFor(kind, codes) {
			read[kind] = ts
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO activity_sync (member_id, source, synced_at, error,
			github_read_at, gitlab_read_at, bitbucket_read_at, jira_read_at)
		VALUES (?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?)
		ON CONFLICT (member_id, source) DO UPDATE SET synced_at = excluded.synced_at, error = excluded.error,
			github_read_at = COALESCE(excluded.github_read_at, activity_sync.github_read_at),
			gitlab_read_at = COALESCE(excluded.gitlab_read_at, activity_sync.gitlab_read_at),
			bitbucket_read_at = COALESCE(excluded.bitbucket_read_at, activity_sync.bitbucket_read_at),
			jira_read_at = COALESCE(excluded.jira_read_at, activity_sync.jira_read_at)`,
		memberID, src, ts, strings.Join(codes, ","), read[HostGitHub], read[HostGitLab], read[HostBitbucket], read["jira"])
	return wrapErr("activity synced", err)
}

// storedHost: NULL for GitHub (and Jira), the kind for the other code hosts.
func storedHost(src, host string) any {
	if src != "g" || EventHost(host) == HostGitHub {
		return nil
	}
	return host
}

// saveResolvedAccounts keeps a GitLab username or Bitbucket account the collector
// found, only where the member has none and no other member has it.
func saveResolvedAccounts(ctx context.Context, tx *sql.Tx, up ActivityUpload, now time.Time) error {
	for kind, col := range map[string]string{HostGitLab: "gitlab_account", HostBitbucket: "bitbucket_account"} {
		v := strings.TrimSpace(up.ResolvedAccounts[kind])
		if kind == HostGitLab {
			v = strings.ToLower(v)
		}
		if v == "" || !validCodeAccount(kind, v) {
			continue
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET `+col+` = ?, updated_at = ? WHERE id = ? AND `+col+` IS NULL
			AND NOT EXISTS (SELECT 1 FROM members o WHERE o.`+col+` = ?)`, v, formatTime(now), up.MemberID, v)
		if err != nil {
			return wrapErr("save "+kind+" account", err)
		}
	}
	return nil
}

func validCodeAccount(kind, v string) bool {
	if kind == HostGitLab {
		return ValidGitLabAccount(v)
	}
	return ValidBitbucketAccount(v)
}
