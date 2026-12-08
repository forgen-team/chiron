package collector

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every outbound call of the collector is listed in the README (English and
// Korean, "What leaves your computer") — adding a Slack method, a host or a
// GitHub path without documenting it fails here.
func TestOutboundCallsAreDocumented(t *testing.T) {
	docs := map[string]string{}
	for _, name := range []string{"README.md", "README.ko.md", "USE-POLICY.md", "USE-POLICY.ko.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		docs[name] = string(b)
	}
	readmes := []string{"README.md", "README.ko.md"}

	methods := make([]string, 0, len(allowedMethods))
	for m := range allowedMethods {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	for _, m := range methods {
		for _, name := range append(readmes, "USE-POLICY.md", "USE-POLICY.ko.md") {
			if !strings.Contains(docs[name], "`"+m+"`") {
				t.Errorf("%s does not list the Slack method %s", name, m)
			}
		}
	}

	hosts := []string{}
	for _, raw := range []string{DefaultSlackAPI, DefaultGitHubAPI, DefaultGoogleAuthURL, DefaultGoogleTokenURL, DefaultGoogleCalendarAPI,
		DefaultGitLabAPI, DefaultBitbucketAPI} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, u.Host)
	}
	for _, h := range hosts {
		for _, name := range readmes {
			if !strings.Contains(docs[name], h) {
				t.Errorf("%s does not name the host %s", name, h)
			}
		}
	}

	// The two GitHub paths (githubAllowed) and the one Calendar path.
	for _, frag := range []string{"/pulls`", "/commits`", calendarEventsPath} {
		for _, name := range readmes {
			if !strings.Contains(docs[name], frag) {
				t.Errorf("%s does not list %q", name, frag)
			}
		}
	}
	if len(githubAllowed) != 2 {
		t.Errorf("githubAllowed has %d paths — update the README table and this test", len(githubAllowed))
	}
	for _, frag := range []string{"/pulls`", "/commits`"} {
		for _, name := range []string{"USE-POLICY.md", "USE-POLICY.ko.md"} {
			if !strings.Contains(docs[name], frag) {
				t.Errorf("%s does not list the GitHub path %q", name, frag)
			}
		}
	}

	// Code hosts (027): GitHub activity search, GitLab (gitlabAllowed), Bitbucket Cloud and Data Center
	// (bitbucketCloudAllowed, bitbucketDCAllowed), the self-hosted bases and the CLI token commands.
	if len(gitlabAllowed) != 3 || len(bitbucketCloudAllowed) != 3 || len(bitbucketDCAllowed) != 3 {
		t.Errorf("code host allowlists changed (%d %d %d) — update the README tables and this test",
			len(gitlabAllowed), len(bitbucketCloudAllowed), len(bitbucketDCAllowed))
	}
	for _, frag := range []string{"`GET search/issues`", "`GET search/users`", "/api/v3/",
		"`GET projects/{", "/merge_requests`", "`GET groups/{", "`GET users?search=`", "/api/v4/",
		"`GET workspaces/{ws}/pullrequests/{", "`GET repositories/{ws}/{repo}/pullrequests`", "`GET repositories/{ws}`",
		"/pull-requests`", "`GET projects/{KEY}/repos`", "`GET users?filter=`", "/rest/api/1.0/",
		"gh auth token --hostname", "glab config get token --host",
		GitHubTokenEnv, GitLabTokenEnv, BitbucketTokenEnv, "gitlab-token", "bitbucket-token"} {
		for _, name := range readmes {
			if !strings.Contains(docs[name], frag) {
				t.Errorf("%s does not list %q", name, frag)
			}
		}
	}
	// Code host lists (031): githubCatalogAllowed, gitlabCatalogAllowed, bitbucketCloudCatalogAllowed, bitbucketDCCatalogAllowed.
	if len(githubCatalogAllowed) != 5 || len(gitlabCatalogAllowed) != 3 || len(bitbucketCloudCatalogAllowed) != 3 || len(bitbucketDCCatalogAllowed) != 3 {
		t.Errorf("code host list allowlists changed (%d %d %d %d) — update the README tables and this test", len(githubCatalogAllowed),
			len(gitlabCatalogAllowed), len(bitbucketCloudCatalogAllowed), len(bitbucketDCCatalogAllowed))
	}
	for _, frag := range []string{"`GET user`", "`GET user/orgs`", "`GET user/repos`", "`GET orgs/{org}/members`", "`GET users/{login}`",
		"`GET groups`", "`GET projects`", "`GET groups/{id}/members/all`",
		"`GET user/permissions/workspaces`", "`GET workspaces/{ws}/members`", "`GET repos`", "`GET users`"} {
		for _, name := range readmes {
			if !strings.Contains(docs[name], frag) {
				t.Errorf("%s does not list %q", name, frag)
			}
		}
	}
	for name, frag := range map[string]string{"USE-POLICY.ko.md": "코드 호스트 목록", "USE-POLICY.md": "Code host lists"} {
		if !strings.Contains(docs[name], frag) {
			t.Errorf("%s does not describe %q", name, frag)
		}
	}
	for _, name := range []string{"USE-POLICY.md", "USE-POLICY.ko.md"} {
		for _, word := range []string{"GitHub", "GitLab", "Bitbucket", "/MR", "diff"} {
			if !strings.Contains(docs[name], word) {
				t.Errorf("%s does not name %q", name, word)
			}
		}
	}
}
