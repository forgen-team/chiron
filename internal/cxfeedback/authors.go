package cxfeedback

import (
	"regexp"
	"strings"
)

// 공동 작성자 규칙(리드 결정 2026-11-28): "PR 커밋의 다른 작성자" — 단 봇(로그인 `[bot]`·type Bot),
// 머지 커밋(부모 2개 이상), AI 표기(작성자 이름·로그인이 AI 도구)는 사람으로 세지 않는다.
// 커밋 메시지의 `Co-authored-by:` 줄은 사람이든 AI 든 쓰지 않는다(읽지도 않는다).
// 수집기(internal/collector/github.go)가 거르고, 서버(ReceivePRs)가 로그인으로 다시 거른다.

// aiTools are AI coding tools that appear as commit or PR authors [제안값 — 알려진 이름, 늘어나면 더한다].
var aiTools = []string{"claude", "anthropic", "copilot", "cursor", "devin", "codex", "openai", "chatgpt", "gemini", "aider",
	"sweep", "coderabbit", "codegen", "tabnine", "amazon-q", "codewhisperer"}

var nameParts = regexp.MustCompile(`[^a-z0-9]+`)

// IsBotLogin: a GitHub App / bot account.
func IsBotLogin(login, accountType string) bool {
	return accountType == "Bot" || strings.HasSuffix(strings.ToLower(login), "[bot]")
}

// IsAIAuthor: the login or the commit author name names an AI tool, as a
// whole word or a hyphen/space-separated part ("claude", "Claude Code",
// "copilot-swe-agent", "devin-ai-integration"). A login that only contains
// the letters inside a longer word (e.g. "claudette") is a person.
func IsAIAuthor(login, name string) bool {
	for _, s := range []string{login, name} {
		for _, part := range nameParts.Split(strings.ToLower(s), -1) {
			for _, tool := range aiTools {
				if part == tool || strings.Contains(tool, "-") && strings.Contains(strings.ToLower(s), tool) {
					return true
				}
			}
		}
	}
	return false
}

// HumanLogin is the lower-case login when it can count as a maker, "" for bots and AI tools.
func HumanLogin(login, accountType, name string) string {
	if login == "" || IsBotLogin(login, accountType) || IsAIAuthor(login, name) {
		return ""
	}
	return strings.ToLower(login)
}
