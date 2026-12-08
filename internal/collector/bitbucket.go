package collector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// Bitbucket 활동(027): 팀원 계정별 PR(연 것·머지·닫힘)과 리뷰어로 지정된 PR. GET 만, 아래 허용 경로만.
//   Cloud(api.bitbucket.org/2.0): 작성한 PR 은 워크스페이스 단위(workspaces/{ws}/pullrequests/{계정}),
//     리뷰는 저장소마다(repositories/{ws}/{repo}/pullrequests?q=reviewers.account_id=…), 워크스페이스 범위면
//     최근 저장소 목록(repositories/{ws}?sort=-updated_on). Cloud 에는 이메일로 계정 찾기가 없다.
//   Data Center(https://<host>/rest/api/1.0): 저장소마다 projects/{KEY}/repos/{slug}/pull-requests(작성자·리뷰어 필터),
//     프로젝트 범위면 projects/{KEY}/repos, 이메일로 사용자 찾기 users?filter=.
// 받는 칸은 id·제목·상태·시각·링크·저장소·작성자·리뷰어(승인 여부)뿐 — 설명·diff·댓글은 디코드하지 않는다(Cloud 는 fields 로 좁힌다).
// 토큰: Cloud 는 "이메일:API 토큰"(Basic) 또는 액세스 토큰(Bearer), Data Center 는 HTTP 액세스 토큰(Bearer).

// DefaultBitbucketAPI is the Bitbucket Cloud REST base (a Data Center host: https://<host>/rest/api/1.0/).
const DefaultBitbucketAPI = "https://api.bitbucket.org/2.0/"

const (
	bbOwner = `([a-z0-9~][a-z0-9._-]{0,61})`
	bbRepo  = `([a-z0-9._-]{1,100})`
	bbKey   = `([A-Z0-9~][A-Z0-9._-]{0,61})` // Data Center project key (upper case in the path)
)

// bitbucketCloudAllowed / bitbucketDCAllowed are the only Bitbucket paths the collector requests (GET only).
var (
	bitbucketCloudAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^workspaces/` + bbOwner + `/pullrequests/[A-Za-z0-9%:._@-]{1,200}$`),
		regexp.MustCompile(`^repositories/` + bbOwner + `/` + bbRepo + `/pullrequests$`),
		regexp.MustCompile(`^repositories/` + bbOwner + `$`),
	}
	bitbucketDCAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^projects/` + bbKey + `/repos/` + bbRepo + `/pull-requests$`),
		regexp.MustCompile(`^projects/` + bbKey + `/repos$`),
		regexp.MustCompile(`^users$`),
	}
)

// [제안값] 질의마다 50개씩 3쪽(Cloud), 100개씩 3쪽(Data Center), 워크스페이스·프로젝트 범위는 저장소 20개까지.
const (
	bitbucketPages    = 3
	bitbucketCloudPer = 50
	bitbucketDCPer    = 100
	bitbucketMaxRepos = 20
)

// bitbucketCloudFields: the only PR fields Bitbucket Cloud returns to the collector.
const bitbucketCloudFields = "next,values.id,values.title,values.state,values.created_on,values.updated_on,values.links.html.href," +
	"values.destination.repository.full_name,values.author.account_id,values.participants.role,values.participants.approved," +
	"values.participants.user.account_id"

// ErrBitbucketNotAllowed: a path outside the allowlist or a workspace/repository outside the reading scope.
var ErrBitbucketNotAllowed = errors.New("collector: bitbucket request not allowed")

// BitbucketError is a Bitbucket failure with a short code only.
type BitbucketError struct {
	Code string // bitbucket_auth | bitbucket_not_found | bitbucket_rate_limited | bitbucket_error
}

func (e *BitbucketError) Error() string { return "bitbucket: " + e.Code }

// Bitbucket calls Bitbucket Cloud or one Data Center host for the reading scope.
type Bitbucket struct {
	Base   string // DefaultBitbucketAPI or https://<host>/rest/api/1.0/
	DC     bool   // Data Center (a self-hosted host)
	token  string
	Client *http.Client
	scope  []string // workspace (project) or workspace/repo, lower case
}

// bitbucketAPIFor is the REST base of a Bitbucket host (override = Options.BitbucketAPI, tests).
func bitbucketAPIFor(host, override string) string {
	switch {
	case override != "":
		return override
	case host == "":
		return DefaultBitbucketAPI
	}
	return "https://" + host + "/rest/api/1.0/"
}

// inScope: the repository (owner/repo) or, with repo "", the owner is inside the scope.
func (b *Bitbucket) inScope(owner, repo string) bool {
	owner = strings.ToLower(owner)
	for _, s := range b.scope {
		if s == owner || repo != "" && s == owner+"/"+repo {
			return true
		}
		if repo == "" && strings.HasPrefix(s, owner+"/") {
			return true
		}
	}
	return false
}

func (b *Bitbucket) get(ctx context.Context, path string, query url.Values, out any) error {
	allowed := false
	list := bitbucketCloudAllowed
	if b.DC {
		list = bitbucketDCAllowed
	}
	for _, re := range list {
		m := re.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		owner, repo := "", ""
		if len(m) > 1 {
			owner = m[1]
		}
		if len(m) > 2 {
			repo = m[2]
		}
		allowed = owner == "" || !strings.Contains(owner+repo, "..") && b.inScope(owner, repo)
		break
	}
	if !allowed {
		return fmt.Errorf("%w: %s", ErrBitbucketNotAllowed, path)
	}
	return b.fetch(ctx, path, query, out)
}

// fetch is one GET of a path the caller checked (get: the activity allowlists, the catalog: its own).
func (b *Bitbucket) fetch(ctx context.Context, path string, query url.Values, out any) error {
	base := b.Base
	if base == "" {
		base = DefaultBitbucketAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+path+"?"+query.Encode(), nil)
	if err != nil {
		return &BitbucketError{Code: "bitbucket_error"}
	}
	req.Header.Set("Accept", "application/json")
	switch {
	case b.token == "":
	case !b.DC && strings.Contains(b.token, ":"): // Cloud API 토큰: "이메일:토큰" → Basic
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(b.token)))
	default:
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	resp, err := noRedirect(b.Client, 30*time.Second).Do(req)
	if err != nil {
		return &BitbucketError{Code: "bitbucket_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return &BitbucketError{Code: "bitbucket_rate_limited"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &BitbucketError{Code: "bitbucket_auth"}
	case resp.StatusCode == http.StatusNotFound:
		return &BitbucketError{Code: "bitbucket_not_found"}
	case resp.StatusCode != http.StatusOK:
		return &BitbucketError{Code: "bitbucket_error"}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return &BitbucketError{Code: "bitbucket_error"}
	}
	return nil
}

// bitbucketActivity reads one member's PR activity since the target's day (Cloud or Data Center).
func bitbucketActivity(ctx context.Context, b *Bitbucket, account, since string) ([]store.ActivityIncoming, error) {
	if account == "" {
		return nil, nil
	}
	from, err := time.ParseInLocation("2006-01-02", since, seoul)
	if err != nil {
		return nil, err
	}
	if b.DC {
		return bitbucketDCActivity(ctx, b, account, from)
	}
	return bitbucketCloudActivity(ctx, b, account, from)
}

// owners are the workspaces (projects) of the scope, each once.
func (b *Bitbucket) owners() []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range b.scope {
		if !store.ValidBitbucketScope(s) {
			continue
		}
		owner, _, _ := strings.Cut(s, "/")
		if !seen[owner] {
			seen[owner] = true
			out = append(out, owner)
		}
	}
	return out
}

func bbEvent(place, n, title, state, kind, at, link string) store.ActivityIncoming {
	return store.ActivityIncoming{ExtID: store.HostKeyPrefix(store.HostBitbucket) + place + "#" + n + ":" + kind, Kind: kind, Key: "#" + n,
		Title: title, State: state, Place: place, At: at, URL: link, Host: store.HostBitbucket}
}

// bbState: OPEN → open, MERGED → merged, DECLINED / SUPERSEDED → closed.
func bbState(s string) string {
	switch strings.ToUpper(s) {
	case "OPEN":
		return "open"
	case "MERGED":
		return "merged"
	}
	return "closed"
}

// ---- Cloud ----

type bbCloudPR struct {
	ID        int    `json:"id"`
	Title     string `json:"title"`
	State     string `json:"state"`
	CreatedOn string `json:"created_on"`
	UpdatedOn string `json:"updated_on"`
	Links     struct {
		HTML struct {
			Href string `json:"href"`
		} `json:"html"`
	} `json:"links"`
	Destination struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	} `json:"destination"`
	Author *struct {
		AccountID string `json:"account_id"`
	} `json:"author"`
	Participants []struct {
		Role     string `json:"role"`
		Approved bool   `json:"approved"`
		User     *struct {
			AccountID string `json:"account_id"`
		} `json:"user"`
	} `json:"participants"`
}

type bbCloudPage struct {
	Next   string      `json:"next"`
	Values []bbCloudPR `json:"values"`
}

// place is workspace/repo of the PR's destination (lower case), "" if it is not that shape.
func (p bbCloudPR) place() string {
	full := strings.ToLower(p.Destination.Repository.FullName)
	if !store.ValidBitbucketRepo(full) {
		return ""
	}
	return full
}

func (p bbCloudPR) event(place, kind, at string) store.ActivityIncoming {
	return bbEvent(place, strconv.Itoa(p.ID), p.Title, bbState(p.State), kind, utcTime(at), p.Links.HTML.Href)
}

var bbCloudStates = []string{"OPEN", "MERGED", "DECLINED", "SUPERSEDED"}

func bitbucketCloudActivity(ctx context.Context, b *Bitbucket, account string, from time.Time) ([]store.ActivityIncoming, error) {
	out := []store.ActivityIncoming{}
	inScope := func(place string) bool {
		owner, repo, _ := strings.Cut(place, "/")
		return place != "" && b.inScope(owner, repo)
	}
	// 작성한 PR: 워크스페이스마다 한 경로. [가설] 이 경로는 q·sort 를 문서에 적지 않아 상태만 주고 시각은 여기서 거른다.
	for _, ws := range b.owners() {
		prs, err := bbCloudPages(ctx, b, "workspaces/"+ws+"/pullrequests/"+url.PathEscape(account), url.Values{}, from)
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			if place := p.place(); inScope(place) {
				out = append(out, bbCloudAuthored(p, place, from)...)
			}
		}
	}
	// 리뷰: 저장소마다 리뷰어 필터.
	repos, err := bbCloudRepos(ctx, b)
	if err != nil {
		return nil, err
	}
	for _, repo := range repos {
		// [가설] BBQL 필드 reviewers.account_id 와 updated_on >= 형식은 문서 예시(author.uuid=…, updated_on > …)에서 미루어 쓴다.
		q := url.Values{"q": {`reviewers.account_id="` + account + `" AND updated_on >= ` + from.UTC().Format("2006-01-02T15:04:05-07:00")}}
		prs, err := bbCloudPages(ctx, b, "repositories/"+repo+"/pullrequests", q, from)
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			place := p.place()
			if place == "" {
				place = repo
			}
			if !inScope(place) || p.Author != nil && p.Author.AccountID == account {
				continue
			}
			approved := false
			for _, pt := range p.Participants {
				if pt.User != nil && pt.User.AccountID == account && pt.Approved {
					approved = true
				}
			}
			// [가설] 열려 있고 아직 승인하지 않음 = 리뷰 요청, 승인했거나 머지·닫힘 = 리뷰.
			if p.State == "OPEN" && !approved {
				out = append(out, p.event(place, "review_requested", p.UpdatedOn))
			} else {
				out = append(out, p.event(place, "review", p.UpdatedOn))
			}
		}
	}
	return out, nil
}

// bbCloudPages reads up to bitbucketPages pages of PRs updated on or after from.
func bbCloudPages(ctx context.Context, b *Bitbucket, path string, q url.Values, from time.Time) ([]bbCloudPR, error) {
	q.Set("fields", bitbucketCloudFields)
	q.Set("pagelen", strconv.Itoa(bitbucketCloudPer))
	q["state"] = bbCloudStates
	all := []bbCloudPR{}
	for page := 1; page <= bitbucketPages; page++ {
		q.Set("page", strconv.Itoa(page))
		var res bbCloudPage
		if err := b.get(ctx, path, q, &res); err != nil {
			return nil, err
		}
		for _, p := range res.Values {
			if onOrAfter(p.UpdatedOn, from) {
				all = append(all, p)
			}
		}
		if res.Next == "" || len(res.Values) < bitbucketCloudPer {
			break
		}
	}
	return all, nil
}

// bbCloudRepos are the scope's repositories: the listed ones, and each workspace's most recently updated (bitbucketMaxRepos).
func bbCloudRepos(ctx context.Context, b *Bitbucket) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	add := func(r string) {
		if !seen[r] && store.ValidBitbucketRepo(r) {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, s := range b.scope {
		if !store.ValidBitbucketScope(s) {
			continue
		}
		if strings.Contains(s, "/") {
			add(s)
			continue
		}
		var res struct {
			Values []struct {
				FullName string `json:"full_name"`
			} `json:"values"`
		}
		q := url.Values{"sort": {"-updated_on"}, "pagelen": {strconv.Itoa(bitbucketMaxRepos)}, "fields": {"values.full_name"}}
		if err := b.get(ctx, "repositories/"+s, q, &res); err != nil {
			return nil, err
		}
		for _, r := range res.Values {
			if full := strings.ToLower(r.FullName); strings.HasPrefix(full, s+"/") {
				add(full)
			}
		}
	}
	return out, nil
}

// bbCloudAuthored: opened on or after from, and merged or closed — [가설] Cloud 목록에는 머지·닫힌 시각 칸이 없어 updated_on 을 쓴다.
func bbCloudAuthored(p bbCloudPR, place string, from time.Time) []store.ActivityIncoming {
	out := []store.ActivityIncoming{}
	if onOrAfter(p.CreatedOn, from) {
		out = append(out, p.event(place, "pr_opened", p.CreatedOn))
	}
	switch bbState(p.State) {
	case "merged":
		out = append(out, p.event(place, "pr_merged", p.UpdatedOn))
	case "closed":
		out = append(out, p.event(place, "pr_closed", p.UpdatedOn))
	}
	return out
}

// ---- Data Center ----

type bbDCUser struct {
	User *struct {
		Slug string `json:"slug"`
	} `json:"user"`
	Approved bool `json:"approved"`
}

type bbDCPR struct {
	ID          int        `json:"id"`
	Title       string     `json:"title"`
	State       string     `json:"state"`
	CreatedDate int64      `json:"createdDate"` // ms since the epoch
	UpdatedDate int64      `json:"updatedDate"`
	ClosedDate  int64      `json:"closedDate"`
	Author      bbDCUser   `json:"author"`
	Reviewers   []bbDCUser `json:"reviewers"`
	Links       struct {
		Self []struct {
			Href string `json:"href"`
		} `json:"self"`
	} `json:"links"`
}

type bbDCPage struct {
	Values        []bbDCPR `json:"values"`
	IsLastPage    bool     `json:"isLastPage"`
	NextPageStart int      `json:"nextPageStart"`
}

func msTime(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }

func (p bbDCPR) event(place, kind string, at int64) store.ActivityIncoming {
	link := ""
	if len(p.Links.Self) > 0 {
		link = p.Links.Self[0].Href
	}
	return bbEvent(place, strconv.Itoa(p.ID), p.Title, bbState(p.State), kind, msTime(at), link)
}

func bitbucketDCActivity(ctx context.Context, b *Bitbucket, user string, from time.Time) ([]store.ActivityIncoming, error) {
	repos, err := bbDCRepos(ctx, b)
	if err != nil {
		return nil, err
	}
	out := []store.ActivityIncoming{}
	since := from.UnixMilli()
	for _, place := range repos {
		key, slug, _ := strings.Cut(place, "/")
		for _, role := range []string{"AUTHOR", "REVIEWER"} {
			prs, err := bbDCPages(ctx, b, key, slug, role, user, since)
			if err != nil {
				return nil, err
			}
			for _, p := range prs {
				if role == "AUTHOR" {
					out = append(out, bbDCAuthored(p, place, since)...)
					continue
				}
				if p.Author.User != nil && strings.EqualFold(p.Author.User.Slug, user) {
					continue
				}
				approved := false
				for _, r := range p.Reviewers {
					if r.User != nil && strings.EqualFold(r.User.Slug, user) && r.Approved {
						approved = true
					}
				}
				// [가설] 열려 있고 아직 승인하지 않음 = 리뷰 요청, 승인했거나 머지·닫힘 = 리뷰.
				if p.State == "OPEN" && !approved {
					out = append(out, p.event(place, "review_requested", p.UpdatedDate))
				} else {
					out = append(out, p.event(place, "review", p.UpdatedDate))
				}
			}
		}
	}
	return out, nil
}

// bbDCPages lists one repository's PRs where user has role, newest first, until one is older than since.
func bbDCPages(ctx context.Context, b *Bitbucket, key, slug, role, user string, since int64) ([]bbDCPR, error) {
	all := []bbDCPR{}
	start := 0
	for page := 1; page <= bitbucketPages; page++ {
		// [가설] order=NEWEST 는 이 경로의 문서에서 확인하지 못했다(없어도 시각으로 거른다).
		q := url.Values{"state": {"ALL"}, "role.1": {role}, "username.1": {user}, "order": {"NEWEST"},
			"limit": {strconv.Itoa(bitbucketDCPer)}, "start": {strconv.Itoa(start)}}
		var res bbDCPage
		if err := b.get(ctx, "projects/"+strings.ToUpper(key)+"/repos/"+slug+"/pull-requests", q, &res); err != nil {
			return nil, err
		}
		older := false
		for _, p := range res.Values {
			if p.UpdatedDate < since {
				older = true
				continue
			}
			all = append(all, p)
		}
		if older || res.IsLastPage || len(res.Values) == 0 {
			break
		}
		start = res.NextPageStart
	}
	return all, nil
}

// bbDCRepos are the scope's repositories: the listed ones, and each project's first bitbucketMaxRepos.
func bbDCRepos(ctx context.Context, b *Bitbucket) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range b.scope {
		if !store.ValidBitbucketScope(s) {
			continue
		}
		if strings.Contains(s, "/") {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
			continue
		}
		var res struct {
			Values []struct {
				Slug string `json:"slug"`
			} `json:"values"`
		}
		if err := b.get(ctx, "projects/"+strings.ToUpper(s)+"/repos", url.Values{"limit": {strconv.Itoa(bitbucketMaxRepos)}}, &res); err != nil {
			return nil, err
		}
		for _, r := range res.Values {
			if place := s + "/" + strings.ToLower(r.Slug); store.ValidBitbucketRepo(place) && !seen[place] {
				seen[place] = true
				out = append(out, place)
			}
		}
	}
	return out, nil
}

// bbDCAuthored: opened, merged or closed on or after since (closedDate, else updatedDate).
func bbDCAuthored(p bbDCPR, place string, since int64) []store.ActivityIncoming {
	out := []store.ActivityIncoming{}
	if p.CreatedDate >= since {
		out = append(out, p.event(place, "pr_opened", p.CreatedDate))
	}
	at := p.ClosedDate
	if at == 0 {
		at = p.UpdatedDate
	}
	if at >= since {
		switch bbState(p.State) {
		case "merged":
			out = append(out, p.event(place, "pr_merged", at))
		case "closed":
			out = append(out, p.event(place, "pr_closed", at))
		}
	}
	return out
}

// resolveBitbucketUser finds a Data Center user slug by e-mail (exactly one match, same address).
// Bitbucket Cloud has no e-mail lookup: "" (account_not_found).
func resolveBitbucketUser(ctx context.Context, b *Bitbucket, email string) (string, error) {
	if !b.DC || !store.ValidCalendarEmail(email) {
		return "", nil
	}
	var res struct {
		Values []struct {
			Slug         string `json:"slug"`
			EmailAddress string `json:"emailAddress"`
		} `json:"values"`
	}
	// [가설] users?filter= 는 이름·이메일에 그 글자가 든 사용자를 준다. 주소가 똑같은 한 명일 때만 쓴다.
	if err := b.get(ctx, "users", url.Values{"filter": {email}}, &res); err != nil {
		return "", err
	}
	found := ""
	for _, u := range res.Values {
		if strings.EqualFold(u.EmailAddress, email) {
			if found != "" {
				return "", nil
			}
			found = u.Slug
		}
	}
	if !store.ValidBitbucketAccount(found) {
		return "", nil
	}
	return found, nil
}
