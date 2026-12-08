package rehearse

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llmjson"
	"github.com/forgen-team/chiron/internal/pseudo"
)

const coachSystem = `너는 팀장의 말하기 연습을 돌아보게 돕는 코치다. 계약: ` + ContractCoach + `.
입력은 연습한 갈래(branch), 그 갈래가 기대는 가설(basis), 연습 대화(history)다. 사람 이름은 ⟦P3⟧ 같은 토큰이다. 토큰은 그대로 둔다.
규칙
1. 갈래 basis 의 가설과 연결해 "이 갈래에서 다음 한 마디를 어떻게 바꿀지"를 1~2개(각 최대 200자) 제안한다.
2. 팀원이나 팀장의 감정·성격을 단정하지 않는다. 라벨·진단명·점수를 쓰지 않는다. 말과 행동만 다룬다.
출력은 {"comments":["…"]} 모양의 JSON 하나만 낸다.`

type coachInput struct {
	Contract string     `json:"contract"`
	Member   string     `json:"member"`
	Branch   branchWire `json:"branch"`
	Basis    []string   `json:"basis"`
	History  []Line     `json:"history"`
}

// coachTexts: branch summary, sample reply, basis statements, then each line.
func coachTexts(summary, sample string, basis []string, history []Line) []string {
	out := append([]string{summary, sample}, basis...)
	for _, l := range history {
		out = append(out, l.Text)
	}
	return out
}

func coachPrompt(token string, nBasis int, history []Line, p []string) (string, string, error) {
	lines := make([]Line, len(history))
	for i, l := range history {
		lines[i] = Line{Speaker: l.Speaker, Text: p[2+nBasis+i]}
	}
	body, err := json.MarshalIndent(coachInput{Contract: ContractCoach, Member: token, Branch: branchWire{Summary: p[0], SampleReply: p[1]},
		Basis: append([]string{}, p[2:2+nBasis]...), History: lines}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("rehearse: marshal coach: %w", err)
	}
	system := i18n.AIPrompt(i18n.AILang(), coachSystem, extract.LimitPair(MaxCommentRunes)...)
	return system, "아래 연습을 보고 정해진 JSON 하나만 답하세요.\n\n" + string(body), nil
}

// ParseCoach keeps 1~2 comments without label/diagnosis/emotion judgment.
func ParseCoach(reply string, table pseudo.Table) ([]string, error) {
	w, err := llmjson.TryParseJSON[struct {
		Comments []string `json:"comments"`
	}](reply)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	out := []string{}
	for _, c := range w.Comments {
		c = restore(c, table)
		if c == "" || extract.OverLength(c, MaxCommentRunes) || extract.AgentTextViolation(c) != "" {
			continue
		}
		if out = append(out, c); len(out) == MaxComments {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no usable comment", ErrUnusableReply)
	}
	return out, nil
}

// CoachText joins the comments into the stored coach turn.
func CoachText(comments []string) string { return strings.Join(comments, "\n") }
