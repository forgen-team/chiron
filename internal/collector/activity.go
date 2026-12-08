package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/store"
)

// 코드 호스트(GitHub·GitLab·Bitbucket, 024·027)·Jira 활동 수집. chiron 에 대상을 묻고(읽는 범위·팀원 계정·기간), 팀원·출처마다 한 번 올린다.
// 코드 호스트는 출처 하나('g')다: 팀원마다 켜진 모든 호스트를 읽어 한 번에 올리고, 한 호스트가 실패하면 나머지 이벤트와 그 오류 코드를 함께 올린다.
// 정기 수집(매시간)은 모든 대상을, 짧은 확인 작업(5분)은 팀원 추가의 30일 되긁기만 맡는다 —
// 기다리는 되긁기가 없으면 코드 호스트·Jira 를 부르지 않는다(GitLab·Bitbucket·Jira 토큰은 대상이 있을 때만 읽는다).

// seoul is the day boundary of the targets' since (the server's Asia/Seoul day).
var seoul = signals.ActivityZone

// ActivityTargets is GET /v1/collect/activity/targets (backfill = waiting backfills only).
func (c *Chiron) ActivityTargets(ctx context.Context, backfill bool) (store.ActivityTargets, error) {
	var out store.ActivityTargets
	path := "activity/targets"
	if backfill {
		path += "?backfill=1"
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// UploadActivity is POST /v1/collect/activity/events.
func (c *Chiron) UploadActivity(ctx context.Context, up store.ActivityUpload) (store.ActivityReceipt, error) {
	var out store.ActivityReceipt
	err := c.do(ctx, http.MethodPost, "activity/events", up, &out)
	return out, err
}

// ActivitySummary counts one activity run (for the log line).
type ActivitySummary struct {
	Skipped  bool // nothing to read, or a server without this API
	Members  int
	Events   int
	Failures int
	// CatalogHosts / CatalogFailures: code host lists (031) uploaded, and hosts that failed.
	CatalogHosts    int
	CatalogFailures int
}

// collectActivity reads and uploads code host (GitHub·GitLab·Bitbucket) and Jira activity of the targets.
// A server with code hosts (027) sends targets.Code; an older one only targets.GitHub (github.com).
// ghToken is asked only when there is something to read (it may run `gh auth token`).
func collectActivity(ctx context.Context, o Options, chiron *Chiron, ghToken func() string, backfillOnly bool) (ActivitySummary, error) {
	sum := ActivitySummary{}
	targets, err := chiron.ActivityTargets(ctx, backfillOnly)
	if errors.Is(err, ErrChironMissing) || errors.Is(err, ErrChironOff) || err == nil && targets.Empty() {
		sum.Skipped = true
		return sum, nil
	}
	if err != nil {
		return sum, err
	}
	// 목록 읽기(031)는 사용자가 연결 화면에서 기다리고 있으니 먼저 한다.
	if len(targets.Catalog) > 0 {
		if err := collectCatalog(ctx, o, chiron, targets.Catalog, ghToken, &sum); err != nil {
			return sum, err
		}
	}
	switch {
	case targets.Code != nil:
		if len(targets.Code.Members) > 0 {
			readers := codeReaders(ctx, o, targets.Code.Hosts, ghToken)
			list := targets.Code.ErrorList
			read := func(ctx context.Context, m store.ActivityTarget) (store.ActivityUpload, error) {
				up, err := readCode(ctx, readers, m)
				// 두 호스트 이상이 함께 실패하면 모든 코드를 올린다(033) — 그렇다고 알린 서버에만(옛 서버는 모르는 칸을 거절한다).
				if codes := activityErrorCodes(err); list && len(codes) > 1 {
					up.Errors = codes
				}
				return up, err
			}
			if err := uploadEach(ctx, chiron, "g", targets.Code.Members, read, &sum); err != nil {
				return sum, err
			}
		}
	case targets.GitHub != nil && len(targets.GitHub.Members) > 0:
		t := targets.GitHub
		g := &GitHub{Base: o.GitHubAPI, token: ghToken()}
		read := func(ctx context.Context, m store.ActivityTarget) (store.ActivityUpload, error) {
			resolved, events, err := readGitHub(ctx, g, t.Scope, m)
			return store.ActivityUpload{Resolved: resolved, Events: events}, err
		}
		if err := uploadEach(ctx, chiron, "g", t.Members, read, &sum); err != nil {
			return sum, err
		}
	}
	if t := targets.Jira; t != nil && len(t.Members) > 0 {
		if err := collectJira(ctx, o, chiron, t, &sum); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

func collectJira(ctx context.Context, o Options, chiron *Chiron, t *store.JiraTargets, sum *ActivitySummary) error {
	email, token, err := readJiraToken(o.JiraTokenPath, o.getenv)
	j := &Jira{Base: o.JiraAPI, Site: t.Site, email: email, token: token}
	read := func(ctx context.Context, m store.ActivityTarget) (store.ActivityUpload, error) {
		if err != nil || token == "" { // 토큰이 없거나 잘못됨: 이 팀원은 Jira 인증 실패로 닫는다
			return store.ActivityUpload{}, &JiraError{Code: "jira_auth"}
		}
		resolved, events, err := readJira(ctx, j, t.Projects, m)
		return store.ActivityUpload{Resolved: resolved, Events: events}, err
	}
	return uploadEach(ctx, chiron, "j", t.Members, read, sum)
}

// codeReader reads one member's activity on one code host; it records an account it found in up.
type codeReader struct {
	kind string
	fail error // set when the host cannot be read at all (no or a bad token): no call is made
	read func(ctx context.Context, m store.ActivityTarget, up *store.ActivityUpload) ([]store.ActivityIncoming, error)
}

// codeReaders makes one reader per code host that is on. Tokens are read here, once per run, and stay on this Mac.
func codeReaders(ctx context.Context, o Options, hosts []store.CodeHost, ghToken func() string) []codeReader {
	out := []codeReader{}
	for _, h := range hosts {
		switch h.Kind {
		case store.HostGitHub:
			token, err := "", error(nil)
			if h.Host == "" {
				token = ghToken()
			} else {
				token, err = o.codeToken(ctx, store.HostGitHub, h.Host)
			}
			g := &GitHub{Base: githubAPIFor(h.Host, o.GitHubAPI), token: token}
			r := codeReader{kind: h.Kind, read: func(ctx context.Context, m store.ActivityTarget, up *store.ActivityUpload) ([]store.ActivityIncoming, error) {
				resolved, events, err := readGitHub(ctx, g, h.Scope, m)
				up.Resolved = resolved
				return events, err
			}}
			if err != nil {
				r.fail = &GitHubError{Code: "github_auth"}
			}
			out = append(out, r)
		case store.HostGitLab:
			token, err := o.codeToken(ctx, store.HostGitLab, h.Host)
			g := &GitLab{Base: gitlabAPIFor(h.Host, o.GitLabAPI), token: token, scope: h.Scope}
			r := codeReader{kind: h.Kind, read: func(ctx context.Context, m store.ActivityTarget, up *store.ActivityUpload) ([]store.ActivityIncoming, error) {
				user, err := codeAccount(ctx, m, store.HostGitLab, up, func(email string) (string, error) { return resolveGitLabUser(ctx, g, email) })
				if err != nil {
					return nil, err
				}
				return gitlabActivity(ctx, g, user, m.Since)
			}}
			if err != nil || token == "" {
				r.fail = &GitLabError{Code: "gitlab_auth"}
			}
			out = append(out, r)
		case store.HostBitbucket:
			token, err := o.codeToken(ctx, store.HostBitbucket, h.Host)
			b := &Bitbucket{Base: bitbucketAPIFor(h.Host, o.BitbucketAPI), DC: h.Host != "", token: token, scope: h.Scope}
			r := codeReader{kind: h.Kind, read: func(ctx context.Context, m store.ActivityTarget, up *store.ActivityUpload) ([]store.ActivityIncoming, error) {
				account, err := codeAccount(ctx, m, store.HostBitbucket, up, func(email string) (string, error) { return resolveBitbucketUser(ctx, b, email) })
				if err != nil {
					return nil, err
				}
				return bitbucketActivity(ctx, b, account, m.Since)
			}}
			if err != nil || token == "" {
				r.fail = &BitbucketError{Code: "bitbucket_auth"}
			}
			out = append(out, r)
		}
	}
	return out
}

// codeAccount is the member's account on a GitLab or Bitbucket host: the stored one, else one found by e-mail
// (recorded in up.ResolvedAccounts), else errAccountNotFound.
func codeAccount(ctx context.Context, m store.ActivityTarget, kind string, up *store.ActivityUpload, resolve func(string) (string, error)) (string, error) {
	if v := m.Accounts[kind]; v != "" {
		return v, nil
	}
	found, err := resolve(m.Email)
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", errAccountNotFound
	}
	if up.ResolvedAccounts == nil {
		up.ResolvedAccounts = map[string]string{}
	}
	up.ResolvedAccounts[kind] = found
	return found, nil
}

// readCode reads one member on every code host. A host that fails does not stop the others: its
// events are missing and the error carries every failed host's error, hosts in order (errors.Join);
// account_not_found comes after the host errors and only when no host could be read.
func readCode(ctx context.Context, readers []codeReader, m store.ActivityTarget) (store.ActivityUpload, error) {
	up := store.ActivityUpload{}
	events := []store.ActivityIncoming{}
	var hostErrs []error
	noAccount := false
	read := 0
	for _, r := range readers {
		err := r.fail
		if err == nil {
			var evs []store.ActivityIncoming
			evs, err = r.read(ctx, m, &up)
			events = append(events, evs...)
		}
		switch {
		case err == nil:
			read++
		case errors.Is(err, errAccountNotFound):
			noAccount = true
		default:
			hostErrs = append(hostErrs, err)
		}
	}
	// 어느 호스트에서든 읽었으면, 계정이 없는 호스트(예: 이메일로 찾을 수 없는 Bitbucket Cloud)는 실패로 치지 않는다 —
	// 그 팀원이 그 호스트를 안 쓰는 것일 수 있다. 계정 연결은 팀원 설정에서 고른다.
	if noAccount && read == 0 {
		hostErrs = append(hostErrs, errAccountNotFound)
	}
	up.Events = events
	return up, errors.Join(hostErrs...)
}

func readGitHub(ctx context.Context, g *GitHub, scope []string, m store.ActivityTarget) (string, []store.ActivityIncoming, error) {
	login, resolved := m.Account, ""
	if login == "" {
		found, err := resolveGitHubLogin(ctx, g, m.Email)
		if err != nil {
			return "", nil, err
		}
		if found == "" {
			return "", nil, errAccountNotFound
		}
		login, resolved = found, found
	}
	events, err := githubActivity(ctx, g, scope, login, m.Since)
	return resolved, events, err
}

func readJira(ctx context.Context, j *Jira, projects []string, m store.ActivityTarget) (string, []store.ActivityIncoming, error) {
	account, resolved := m.Account, ""
	if account == "" {
		found, err := resolveJiraAccount(ctx, j, m.Email)
		if err != nil {
			return "", nil, err
		}
		if found == "" {
			return "", nil, errAccountNotFound
		}
		account, resolved = found, found
	}
	events, err := jiraActivity(ctx, j, projects, account, m.Since)
	return resolved, events, err
}

var errAccountNotFound = errors.New("collector: no account for that e-mail")

// uploadEach reads every member of one source and uploads the result — the events
// (newest store.ActivityMaxUpload) and, when the read failed, a short error code.
// Code hosts send the events of the hosts that worked together with the failed host's code.
func uploadEach(ctx context.Context, chiron *Chiron, src string, members []store.ActivityTarget,
	read func(context.Context, store.ActivityTarget) (store.ActivityUpload, error), sum *ActivitySummary) error {
	for _, m := range members {
		up, err := read(ctx, m)
		up.MemberID, up.Source, up.Events = m.MemberID, src, newest(up.Events)
		if err != nil {
			up.Error = activityErrorCodes(err)[0]
			sum.Failures++
		}
		_, uerr := chiron.UploadActivity(ctx, up)
		switch {
		case errors.Is(uerr, ErrChironToken):
			return uerr
		case errors.Is(uerr, ErrChironOff): // 그사이 연결이 꺼짐
			return nil
		case uerr != nil:
			sum.Failures++
			continue
		}
		sum.Members++
		sum.Events += len(up.Events)
	}
	return nil
}

func newest(events []store.ActivityIncoming) []store.ActivityIncoming {
	if events == nil {
		return []store.ActivityIncoming{}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At > events[j].At })
	if len(events) > store.ActivityMaxUpload {
		events = events[:store.ActivityMaxUpload]
	}
	return events
}

// activityErrorCodes: the short codes of err in order — one per joined error (readCode), each once.
func activityErrorCodes(err error) []string {
	if err == nil {
		return nil
	}
	errs := []error{err}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		errs = j.Unwrap()
	}
	out := []string{}
	for _, e := range errs {
		if c := activityErrorCode(e); !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		out = append(out, "collector_error")
	}
	return out
}

func activityErrorCode(err error) string {
	var gh *GitHubError
	var gl *GitLabError
	var bb *BitbucketError
	var jira *JiraError
	switch {
	case errors.As(err, &gh):
		return gh.Code
	case errors.As(err, &gl):
		return gl.Code
	case errors.As(err, &bb):
		return bb.Code
	case errors.As(err, &jira):
		return jira.Code
	case errors.Is(err, errAccountNotFound):
		return "account_not_found"
	}
	return "collector_error"
}

// collectActivityOnce runs the activity part and logs one line; it returns the exit code so far.
func collectActivityOnce(ctx context.Context, o Options, chiron *Chiron, ghToken func() string, backfillOnly bool, code int, stdout, stderr io.Writer) int {
	ts := o.Now().Format(time.RFC3339)
	sum, err := collectActivity(ctx, o, chiron, ghToken, backfillOnly)
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "%s chiron collect slack: %s: %v\n", ts, i18n.T("collector.activity"), err)
		return 1
	case sum.Skipped:
		return code
	}
	catalog := sum.CatalogHosts+sum.CatalogFailures > 0
	if !catalog || sum.Members+sum.Failures > 0 {
		fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts, activityDoneLine(sum.Members, sum.Events, sum.Failures))
	}
	if catalog {
		fmt.Fprintf(stdout, "%s chiron collect slack: %s\n", ts, catalogDoneLine(sum.CatalogHosts, sum.CatalogFailures))
	}
	if sum.Failures > 0 || sum.CatalogFailures > 0 {
		return 1
	}
	return code
}
