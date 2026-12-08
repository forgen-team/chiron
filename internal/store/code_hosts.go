package store

import (
	"regexp"
	"slices"
	"strings"
)

// 코드 호스트(027): GitHub 하나였던 활동 출처 'g' 를 GitHub·GitLab·Bitbucket 셋으로 넓힌다.
// 출처 칸(activity_events.source)은 그대로 'g'(= 코드 호스트)이고, 어느 호스트인지는 host 칸(NULL = GitHub)에 둔다.
// 각 호스트는 클라우드(github.com · gitlab.com · bitbucket.org)가 기본이고, 셀프호스트 주소(호스트 이름)를 하나 둘 수 있다.
// 읽는 것은 PR/MR 의 번호·제목·상태·시각·링크·저장소와 리뷰 여부뿐 — 본문·diff·댓글은 계약에 칸이 없다.

// Code host kinds (activity_events.host: NULL for GitHub, else the kind).
const (
	HostGitHub    = "github"
	HostGitLab    = "gitlab"
	HostBitbucket = "bitbucket"
)

// CodeHostKinds in the order the screens list them.
var CodeHostKinds = []string{HostGitHub, HostGitLab, HostBitbucket}

const (
	settingGitHubHost     = "activity_github_host"     // "" = github.com, else a GitHub Enterprise Server host name
	settingGitLabHost     = "activity_gitlab_host"     // "" = gitlab.com
	settingGitLabScope    = "activity_gitlab_scope"    // JSON ["group", "group/sub", "group/project"]
	settingBitbucketHost  = "activity_bitbucket_host"  // "" = bitbucket.org (Cloud), else a Data Center host name
	settingBitbucketScope = "activity_bitbucket_scope" // JSON ["workspace", "workspace/repo"] (Data Center: "project", "project/repo")
)

var (
	hostNamePattern       = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+(?::[0-9]{1,5})?$`)
	gitlabPathPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,254}$`)
	bitbucketScopePattern = regexp.MustCompile(`^[a-z0-9~][a-z0-9._-]{0,61}(?:/[a-z0-9._-]{1,100})?$`)
	bitbucketRepoPattern  = regexp.MustCompile(`^[a-z0-9~][a-z0-9._-]{0,61}/[a-z0-9._-]{1,100}$`)
	gitlabUserPattern     = regexp.MustCompile(`^[a-z0-9_][a-z0-9._-]{0,254}$`)
	bitbucketUserPattern  = regexp.MustCompile(`^[A-Za-z0-9{}:._@-]{1,128}$`)
)

// ValidHostName: a self-hosted server's host name (optionally :port), lower case, no scheme or path.
func ValidHostName(s string) bool { return hostNamePattern.MatchString(s) }

// ValidGitLabScope: a group, subgroup or project path, lower case.
func ValidGitLabScope(s string) bool {
	return gitlabPathPattern.MatchString(s) && !strings.Contains(s, "..") && !strings.Contains(s, "//") &&
		!strings.HasSuffix(s, "/") && strings.Count(s, "/") < 20
}

// ValidGitLabProject: a project path (namespace/…/project).
func ValidGitLabProject(s string) bool { return ValidGitLabScope(s) && strings.Contains(s, "/") }

// ValidBitbucketScope: a workspace (Data Center: project key) or workspace/repo, lower case.
func ValidBitbucketScope(s string) bool {
	return bitbucketScopePattern.MatchString(s) && !strings.Contains(s, "..")
}

// ValidBitbucketRepo: workspace/repo (Data Center: project/repo), lower case.
func ValidBitbucketRepo(s string) bool {
	return bitbucketRepoPattern.MatchString(s) && !strings.Contains(s, "..")
}

// ValidGitLabAccount: a GitLab username (lower case).
func ValidGitLabAccount(s string) bool {
	return gitlabUserPattern.MatchString(s) && !strings.Contains(s, "..")
}

// ValidBitbucketAccount: a Bitbucket Cloud account id (557058:…, {uuid}) or a Data Center user slug.
func ValidBitbucketAccount(s string) bool { return bitbucketUserPattern.MatchString(s) }

// CodeHost is one code host the collector reads: its kind, its host name ("" = the cloud) and the reading scope.
type CodeHost struct {
	Kind  string   `json:"kind"`
	Host  string   `json:"host"`
	Scope []string `json:"scope"`
}

// GitLabOn / BitbucketOn: the host has a reading scope. CodeOn: any code host is on (source 'g').
func (v ActivitySettings) GitLabOn() bool    { return len(v.GitLabScope) > 0 }
func (v ActivitySettings) BitbucketOn() bool { return len(v.BitbucketScope) > 0 }
func (v ActivitySettings) CodeOn() bool      { return v.GitHubOn() || v.GitLabOn() || v.BitbucketOn() }

// CodeHosts are the code hosts that are on.
func (v ActivitySettings) CodeHosts() []CodeHost {
	out := []CodeHost{}
	if v.GitHubOn() {
		out = append(out, CodeHost{Kind: HostGitHub, Host: v.GitHubHost, Scope: v.GitHubScope})
	}
	if v.GitLabOn() {
		out = append(out, CodeHost{Kind: HostGitLab, Host: v.GitLabHost, Scope: v.GitLabScope})
	}
	if v.BitbucketOn() {
		out = append(out, CodeHost{Kind: HostBitbucket, Host: v.BitbucketHost, Scope: v.BitbucketScope})
	}
	return out
}

// hostOn: that kind of code host is on.
func (v ActivitySettings) hostOn(kind string) bool {
	switch kind {
	case HostGitHub:
		return v.GitHubOn()
	case HostGitLab:
		return v.GitLabOn()
	case HostBitbucket:
		return v.BitbucketOn()
	}
	return false
}

// WebHost is the host name links of that kind must point to (the cloud's unless self-hosted).
func (v ActivitySettings) WebHost(kind string) string {
	switch kind {
	case HostGitLab:
		return orDefault(v.GitLabHost, "gitlab.com")
	case HostBitbucket:
		return orDefault(v.BitbucketHost, "bitbucket.org")
	}
	return orDefault(v.GitHubHost, "github.com")
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// EventHost is the kind of an incoming event's host ("" = GitHub, for collectors before 027).
func EventHost(host string) string {
	if host == "" {
		return HostGitHub
	}
	return host
}

// HostKeyPrefix is what a promise key puts before 'place#N': none for GitHub (keys before 027), 'gl:' or 'bb:'.
func HostKeyPrefix(kind string) string {
	switch kind {
	case HostGitLab:
		return "gl:"
	case HostBitbucket:
		return "bb:"
	}
	return ""
}

// validCodePlace: the event's place is a repository of that host inside the reading scope.
func validCodePlace(kind, place string, set ActivitySettings) bool {
	switch kind {
	case HostGitHub:
		return inGitHubScope(place, set.GitHubScope)
	case HostGitLab:
		return ValidGitLabProject(place) && slices.ContainsFunc(set.GitLabScope, func(s string) bool { return place == s || strings.HasPrefix(place, s+"/") })
	case HostBitbucket:
		owner, _, _ := strings.Cut(place, "/")
		return ValidBitbucketRepo(place) && (slices.Contains(set.BitbucketScope, place) || slices.Contains(set.BitbucketScope, owner))
	}
	return false
}

// normalizeHostName: lower case, no scheme, no trailing slash; the cloud's own name means "".
func normalizeHostName(s, cloud string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s = strings.TrimSuffix(s, "/")
	if s == cloud || s == "www."+cloud || s == "api."+cloud {
		return ""
	}
	return s
}

// normalizeScopeEntry: lower case, without the host's address, a trailing slash or '/*'.
func normalizeScopeEntry(s, host string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://" + host + "/", "http://" + host + "/", host + "/"} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimSuffix(strings.TrimSuffix(s, "/"), "/*")
}
