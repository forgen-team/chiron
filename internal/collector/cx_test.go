package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/cxfeedback"
)

const githubToken = "ghp_fake-readonly-SECRET-9876"

type fakeGitHub struct {
	mu    sync.Mutex
	paths []string
	auth  []string
}

func (f *fakeGitHub) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		merged := func(h int) string { return now.Add(-time.Duration(h) * time.Hour).UTC().Format(time.RFC3339) }
		switch r.URL.Path {
		case "/repos/acme/app/pulls":
			pulls := []map[string]any{
				{"number": 12, "title": "예약 화면 새로 고침", "html_url": "https://github.com/acme/app/pull/12", "merged_at": merged(30), "updated_at": merged(29),
					"user": map[string]any{"login": "Jieun-Dev", "type": "User"}, "body": "본문은 받지 않는다"},
				{"number": 13, "title": "닫기만 한 PR", "html_url": "https://github.com/acme/app/pull/13", "merged_at": nil, "updated_at": merged(31),
					"user": map[string]any{"login": "minsu", "type": "User"}},
				{"number": 14, "title": "Bump deps", "html_url": "https://github.com/acme/app/pull/14", "merged_at": merged(32), "updated_at": merged(32),
					"user": map[string]any{"login": "dependabot[bot]", "type": "Bot"}},
				{"number": 3, "title": "오래된 PR", "html_url": "https://github.com/acme/app/pull/3", "merged_at": merged(24 * 60), "updated_at": merged(24 * 60),
					"user": map[string]any{"login": "minsu", "type": "User"}},
			}
			_ = json.NewEncoder(w).Encode(pulls)
		case "/repos/acme/app/pulls/12/commits":
			commits := []map[string]any{
				{"sha": "a", "commit": map[string]any{"message": "커밋 메시지는 쓰지 않는다"}, "author": map[string]any{"login": "jieun-dev", "type": "User"}},
				{"sha": "b", "author": map[string]any{"login": "Minsu", "type": "User"}},
				{"sha": "c", "author": map[string]any{"login": "github-actions[bot]", "type": "Bot"}},
				{"sha": "d", "author": nil},
			}
			_ = json.NewEncoder(w).Encode(commits)
		default:
			t.Errorf("unexpected github call %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

func cxSlack() *fakeSlack {
	return &fakeSlack{answer: func(method string, form url.Values) (int, string) {
		switch method {
		case "auth.test":
			return 200, `{"ok":true,"url":"https://acme.slack.com/","user_id":"U0OWNER01"}`
		case "conversations.history":
			if form.Get("cursor") == "" {
				msgs := []map[string]any{
					{"ts": stamp(2, 1), "text": "예약 화면이 빨라졌다고 원장님이 좋아하세요", "user": "U0CX00001"},
					{"ts": stamp(3, 2), "text": "", "user": "U0CX00001"},
					{"ts": stamp(4, 3), "text": "<@U0NEW0001> 님이 채널에 참여", "subtype": "channel_join"},
					{"ts": stamp(5, 4), "text": "[채널톡] 예약 저장이 안 돼요", "bot_id": "B0CHAN001", "subtype": "bot_message"},
				}
				b, _ := json.Marshal(msgs)
				return 200, `{"ok":true,"messages":` + string(b) + `,"response_metadata":{"next_cursor":"page2"}}`
			}
			b, _ := json.Marshal([]map[string]any{{"ts": stamp(6, 5), "text": "문자 발송 설정은 어디 있나요?", "user": "U0CX00002"}})
			return 200, `{"ok":true,"messages":` + string(b) + `,"response_metadata":{"next_cursor":""}}`
		}
		return 200, `{"ok":false,"error":"unknown_method"}`
	}}
}

// CX 피드백(016): 서버가 지정한 채널만 conversations.history, 지정 저장소만 PR 메타데이터(두 경로만),
// 글쓴이 ID·PR 본문·커밋 메시지는 올리지 않는다. 슬랙·GitHub 토큰은 각자 Authorization 에만.
func TestCollectCX(t *testing.T) {
	slack, gh := cxSlack(), &fakeGitHub{}
	since := now.Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	chiron := &fakeChiron{cx: &cxfeedback.Targets{
		Channels: []cxfeedback.ChannelTarget{{ID: "C0CXDESK1", Oldest: "1700000000.000000"}},
		Repos:    []cxfeedback.RepoTarget{{Repo: "acme/app", Since: since}}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	e.o.GitHubAPI = gh.server(t)
	e.o.GitHubTokenPath = filepath.Join(t.TempDir(), "github-token")
	e.o.Getenv = func(k string) string {
		if k == GitHubTokenEnv {
			return githubToken
		}
		return ""
	}
	code, out, errOut := e.run(t)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if strings.Join(slack.methods, ",") != "auth.test,conversations.history,conversations.history" {
		t.Fatalf("slack calls %v", slack.methods)
	}
	for _, f := range slack.forms[1:] {
		if f.Get("channel") != "C0CXDESK1" || f.Get("oldest") != "1700000000.000000" {
			t.Fatalf("history form %v", f)
		}
	}
	if len(chiron.cxFeedback) != 1 || chiron.cxFeedback[0].ChannelID != "C0CXDESK1" {
		t.Fatalf("feedback uploads %+v", chiron.cxFeedback)
	}
	var texts []string
	for _, m := range chiron.cxFeedback[0].Messages {
		texts = append(texts, m.Text)
		if m.Permalink != "https://acme.slack.com/archives/C0CXDESK1/p"+strings.ReplaceAll(m.TS, ".", "") {
			t.Errorf("permalink %s", m.Permalink)
		}
	}
	if strings.Join(texts, "|") != "예약 화면이 빨라졌다고 원장님이 좋아하세요|[채널톡] 예약 저장이 안 돼요|문자 발송 설정은 어디 있나요?" {
		t.Fatalf("texts %v", texts)
	}
	want := "GET /repos/acme/app/pulls,GET /repos/acme/app/pulls/12/commits"
	if strings.Join(gh.paths, ",") != want {
		t.Fatalf("github calls %v", gh.paths)
	}
	for _, a := range gh.auth {
		if a != "Bearer "+githubToken {
			t.Fatalf("github auth %q", a)
		}
	}
	if len(chiron.cxPRs) != 1 || len(chiron.cxPRs[0].PRs) != 1 {
		t.Fatalf("pr uploads %+v", chiron.cxPRs)
	}
	pr := chiron.cxPRs[0].PRs[0]
	if pr.Number != 12 || pr.Author != "jieun-dev" || strings.Join(pr.Coauthors, ",") != "minsu" || pr.URL != "https://github.com/acme/app/pull/12" {
		t.Fatalf("pr %+v", pr)
	}
	raw := strings.Join(chiron.raw, "\n")
	for _, leak := range []string{githubToken, slackToken, "U0CX00001", "B0CHAN001", "본문은 받지 않는다", "커밋 메시지는", "dependabot"} {
		if strings.Contains(raw+out+errOut, leak) {
			t.Errorf("%q reached chiron or the log", leak)
		}
	}
	if !strings.Contains(out, "CX 채널 1개 글 3건, 저장소 1개 PR 1건, 못 읽은 곳 0") {
		t.Fatalf("log %q", out)
	}
}

// CX 가 꺼져 있으면(409) 슬랙·GitHub 를 부르지 않는다.
func TestCollectCXOff(t *testing.T) {
	slack, gh := cxSlack(), &fakeGitHub{}
	chiron := &fakeChiron{}
	e := newEnv(t, slack.server(t), chiron.server(t))
	e.o.GitHubAPI = gh.server(t)
	if code, out, errOut := e.run(t); code != 0 || len(slack.methods) != 0 || len(gh.paths) != 0 {
		t.Fatalf("exit %d slack %v gh %v\n%s%s", code, slack.methods, gh.paths, out, errOut)
	}
}

// GitHub 는 지정 저장소의 두 경로(PR 목록·PR 커밋 목록)만 GET — 그 밖은 네트워크 전에 거부.
func TestGitHubPathAllowlist(t *testing.T) {
	gh := &fakeGitHub{}
	g := NewGitHub(githubToken, []string{"acme/app"})
	g.Base = gh.server(t)
	for _, path := range []string{"repos/acme/app/pulls/12/reviews", "repos/acme/app/pulls/12/files", "repos/acme/app/contents/README.md",
		"repos/acme/app/commits", "repos/acme/other/pulls", "repos/acme/app/issues", "search/code", "user", "repos/acme/app/pulls/12/comments",
		"repos/acme/../pulls"} {
		var out any
		if err := g.get(context.Background(), path, url.Values{}, &out); !errors.Is(err, ErrGitHubNotAllowed) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if len(gh.paths) != 0 {
		t.Fatalf("a refused path reached GitHub: %v", gh.paths)
	}
	if len(githubAllowed) != 2 {
		t.Fatalf("github paths %v", githubAllowed)
	}
}

func TestReadGitHubToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "github-token")
	none := func(string) string { return "" }
	if tok, err := readGitHubToken(path, none); err != nil || tok != "" {
		t.Fatalf("missing file: %q %v", tok, err)
	}
	if err := os.WriteFile(path, []byte(githubToken+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readGitHubToken(path, none); err == nil || strings.Contains(err.Error(), githubToken) {
		t.Fatalf("a file others can read: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, err := readGitHubToken(path, none); err != nil || tok != githubToken {
		t.Fatalf("file: %q %v", tok, err)
	}
	env := func(k string) string { return map[string]string{GitHubTokenEnv: "ghp_from_env"}[k] }
	if tok, err := readGitHubToken(path, env); err != nil || tok != "ghp_from_env" {
		t.Fatalf("env: %q %v", tok, err)
	}
}

func TestSplitItems(t *testing.T) {
	items := make([]cxfeedback.IncomingMessage, 450)
	for i := range items {
		items[i] = cxfeedback.IncomingMessage{TS: fmt.Sprintf("1700000000.%06d", i), Text: "짧은 글"}
	}
	parts := splitItems(items)
	if len(parts) != 3 || len(parts[0]) != 200 || len(parts[2]) != 50 {
		t.Fatalf("parts %d", len(parts))
	}
	big := make([]cxfeedback.IncomingMessage, 60)
	for i := range big {
		big[i] = cxfeedback.IncomingMessage{Text: strings.Repeat("가", 6000)}
	}
	for _, p := range splitItems(big) {
		b, _ := json.Marshal(cxfeedback.FeedbackUpload{ChannelID: "C0CXDESK1", Messages: p})
		if len(b) > 1<<20 {
			t.Fatalf("part of %d bytes", len(b))
		}
	}
}

// 공동 작성자 사례 표(리드 결정 2026-11-28): PR 커밋의 다른 작성자 중 사람만.
// 봇·머지 커밋(부모 2개 이상)·AI 도구(로그인·작성자 이름)는 빼고, 커밋 메시지의 Co-authored-by 는 쓰지 않는다.
func TestCoauthorRules(t *testing.T) {
	one := []map[string]string{{"sha": "p1"}}
	two := []map[string]string{{"sha": "p1"}, {"sha": "p2"}}
	commit := func(login, kind, name string, parents []map[string]string, message string) map[string]any {
		c := map[string]any{"sha": login + name, "parents": parents, "commit": map[string]any{"author": map[string]any{"name": name}, "message": message}}
		if login != "" {
			c["author"] = map[string]any{"login": login, "type": kind}
		}
		return c
	}
	cases := []struct {
		name   string
		commit map[string]any
		want   bool // counted as co-author
	}{
		{"사람", commit("Minsu", "User", "김민수", one, "예약 저장 고침"), true},
		{"사람 + Co-authored-by Claude 줄", commit("hana", "User", "하나", one, "고침\n\nCo-authored-by: Claude <noreply@anthropic.com>"), true},
		{"봇", commit("github-actions[bot]", "Bot", "github-actions", one, "chore"), false},
		{"머지 커밋", commit("dain", "User", "다인", two, "Merge branch 'main'"), false},
		{"Claude 작성자(이름, 사람 계정에 붙은 AI 커밋)", commit("sora", "User", "Claude", one, "feat"), false},
		{"Claude 작성자(로그인)", commit("claude", "User", "", one, "feat"), false},
		{"Copilot", commit("Copilot", "Bot", "Copilot", one, "feat"), false},
		{"Copilot 에이전트 계정", commit("copilot-swe-agent", "User", "copilot-swe-agent", one, "feat"), false},
		{"GitHub 계정 없는 커밋", commit("", "", "누군가", one, "feat"), false},
	}
	var commits []map[string]any
	for _, c := range cases {
		commits = append(commits, c.commit)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(commits)
	}))
	t.Cleanup(srv.Close)
	g := NewGitHub("", []string{"acme/app"})
	g.Base = srv.URL + "/"
	got, err := g.coauthors(context.Background(), "acme/app", 12, "jieun-dev")
	if err != nil {
		t.Fatal(err)
	}
	counted := map[string]bool{}
	for _, l := range got {
		counted[l] = true
	}
	for _, c := range cases {
		login, _ := c.commit["author"].(map[string]any)
		l, _ := login["login"].(string)
		if counted[strings.ToLower(l)] != c.want {
			t.Errorf("%s: counted=%v, want %v (got %v)", c.name, counted[strings.ToLower(l)], c.want, got)
		}
	}
	if strings.Join(got, ",") != "minsu,hana" {
		t.Fatalf("co-authors %v", got)
	}
	for _, l := range got {
		if strings.Contains(l, "claude") {
			t.Fatalf("Co-authored-by line was used: %v", got)
		}
	}
}
