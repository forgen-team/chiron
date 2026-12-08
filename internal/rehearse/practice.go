package rehearse

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llmjson"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Practice and feedback limits.
const (
	MaxAgentTurns = 8 // 말하기 연습: 기본 최대 8턴
	// [제안값] 내 말 한 번의 길이(말풍선 하나).
	MaxLineRunes = 500
	// 피드백 AI 코멘트: 1~2개.
	MaxComments = 2
	// [제안값] 코멘트 하나의 길이.
	MaxCommentRunes = 200
	// ChannelAxis is the 소통 채널 axis: its known preferences are the "근거 있는 선호" to keep (피드백 규칙).
	ChannelAxis = "channel"
)

const practiceSystem = `너는 팀장의 말하기 연습 상대로 팀원 %s 를 연기한다. 계약: ` + ContractPractice + `.
고정 조건: 이번 연습은 아래 갈래(branch)의 반응이다. 갈래 밖으로 튀지 않는다 — 매 대답이 이 갈래 요약과 맞아야 한다.
갈래: %s

` + personaRules + `
6. 대답은 %s 가 할 법한 말 한두 문장(최대 400자)이다. 해설·무대 지시를 붙이지 않는다.

출력은 {"reply":"…"} 모양의 JSON 하나만 낸다.`

// Line is one practice line for the prompt.
type Line struct {
	Speaker string `json:"speaker"` // me | agent
	Text    string `json:"text"`
}

type practiceInput struct {
	Contract  string        `json:"contract"`
	Member    string        `json:"member"`
	Situation string        `json:"situation"`
	Branch    branchWire    `json:"branch"`
	Known     []KnownAxis   `json:"known"`
	Unknown   []UnknownItem `json:"unknown"`
	History   []Line        `json:"history"`
}

type branchWire struct {
	Summary     string `json:"summary"`
	SampleReply string `json:"sample_reply"`
}

// practiceTexts lists what a practice turn sends, in order: situation, branch
// summary and sample reply, the injection, every line so far, the new line.
func practiceTexts(r store.Rehearsal, b store.RehearsalBranch, inj Injection, history []Line, line string) []string {
	out := append([]string{r.Situation, b.Summary, b.SampleReply}, inj.Texts()...)
	for _, l := range history {
		out = append(out, l.Text)
	}
	return append(out, line)
}

func practicePrompt(token string, inj Injection, history []Line, p []string) (string, string, error) {
	n := len(inj.Texts())
	pinj := inj.WithTexts(p[3 : 3+n])
	lines := make([]Line, 0, len(history)+1)
	for i, l := range history {
		lines = append(lines, Line{Speaker: l.Speaker, Text: p[3+n+i]})
	}
	lines = append(lines, Line{Speaker: store.SpeakerMe, Text: p[len(p)-1]})
	body, err := json.MarshalIndent(practiceInput{Contract: ContractPractice, Member: token, Situation: p[0],
		Branch: branchWire{Summary: p[1], SampleReply: p[2]}, Known: pinj.Known, Unknown: pinj.Unknown, History: lines}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("rehearse: marshal practice: %w", err)
	}
	system := i18n.AIPrompt(i18n.AILang(), fmt.Sprintf(practiceSystem, token, p[1], token), extract.LimitPair(MaxReplyRunes)...)
	return system, "history 의 마지막 말(me)에 대한 대답을 정해진 JSON 하나만 답하세요.\n\n" + string(body), nil
}

// ParsePractice reads the agent's reply line (tokens restored).
func ParsePractice(reply string, table pseudo.Table) (string, error) {
	w, err := llmjson.TryParseJSON[struct {
		Reply string `json:"reply"`
	}](reply)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	text := restore(w.Reply, table)
	if text == "" || extract.OverLength(text, MaxReplyRunes) || extract.HasLabelOrDiagnosis(text) {
		return "", fmt.Errorf("%w: reply line", ErrUnusableReply)
	}
	return text, nil
}

// Rules is the rule part of the feedback (피드백 규칙). Counts, not a score.
type Rules struct {
	MyLines      int `json:"myLines"`
	EndedWithAsk int `json:"endedWithQuestion"`
	// Preferences are known 소통 채널 hypotheses to check against (사용자가 체크).
	Preferences []string `json:"preferences"`
}

// FeedbackRules counts my lines of the branch that end with a question and
// lists the evidenced channel preferences. Whether the first line gave a
// reason is the owner's own check on the screen ("사용자가 체크").
func FeedbackRules(turns []store.RehearsalTurn, branchID string, inj Injection) Rules {
	r := Rules{Preferences: []string{}}
	for _, t := range turns {
		if t.Speaker != store.SpeakerMe || t.BranchID == nil || *t.BranchID != branchID {
			continue
		}
		r.MyLines++
		if endsWithQuestion(t.Text) {
			r.EndedWithAsk++
		}
	}
	for _, a := range inj.Known {
		if a.Key != ChannelAxis {
			continue
		}
		for _, h := range a.Hypotheses {
			if h.Level != persona.Low {
				r.Preferences = append(r.Preferences, h.Statement)
			}
		}
	}
	return r
}

// endsWithQuestion [추정]: 물음표로 끝나는 말만 질문으로 센다(어미 판별은 하지 않음).
func endsWithQuestion(s string) bool {
	s = strings.TrimRight(strings.TrimSpace(s), " .…~)」\"'")
	return strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？")
}
