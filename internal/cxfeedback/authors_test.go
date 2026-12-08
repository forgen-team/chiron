package cxfeedback

import (
	"context"
	"strings"
	"testing"
	"time"
)

// 공동 작성자 사례 표(리드 결정 2026-11-28): 사람만 — 봇·AI 도구 표기는 뺀다(머지 커밋은 수집기 TestCoauthorRules).
func TestHumanLogin(t *testing.T) {
	cases := []struct {
		login, kind, name, want string
	}{
		{"Minsu", "User", "김민수", "minsu"},
		{"jieun-dev", "User", "", "jieun-dev"},
		{"claudette", "User", "Claudette Kim", "claudette"}, // 낱말 안에 든 글자는 사람
		{"dependabot[bot]", "Bot", "", ""},
		{"github-actions[bot]", "", "", ""},
		{"renovate", "Bot", "", ""},
		{"claude", "User", "", ""},
		{"claude-code", "User", "Claude", ""},
		{"jieun-dev", "User", "Claude Code", ""}, // 커밋 작성자 이름이 AI 도구
		{"Copilot", "Bot", "", ""},
		{"copilot-swe-agent", "User", "", ""},
		{"cursor-agent", "User", "Cursor Agent", ""},
		{"devin-ai-integration", "User", "", ""},
		{"openai-codex", "User", "", ""},
		{"", "User", "", ""},
	}
	for _, c := range cases {
		if got := HumanLogin(c.login, c.kind, c.name); got != c.want {
			t.Errorf("HumanLogin(%q, %q, %q) = %q, want %q", c.login, c.kind, c.name, got, c.want)
		}
	}
}

// 서버도 다시 거른다: AI 도구 로그인은 작성자·공동 작성자가 되지 않는다(봇 [bot] 은 로그인 형식에서 빠짐).
func TestReceivePRsDropsAIAndBots(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	merged := now.Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	up := PRUpload{Repo: "acme/app", PRs: []IncomingPR{{Number: 12, Title: "예약 화면", URL: "https://github.com/acme/app/pull/12", MergedAt: merged,
		Author: "devin-ai-integration", Coauthors: []string{"minsu", "copilot", "claude-code", "dependabot[bot]", "cursor-agent", "jieun-dev"}}}}
	if _, err := f.svc.ReceivePRs(ctx, up); err != nil {
		t.Fatal(err)
	}
	feats, _ := f.st.ListCXFeatures(ctx)
	var logins []string
	for _, a := range feats[0].PRs[0].Authors {
		logins = append(logins, a.Role+":"+a.Login)
	}
	if strings.Join(logins, ",") != "coauthor:jieun-dev,coauthor:minsu" {
		t.Fatalf("authors %v", logins)
	}
}
