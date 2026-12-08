package rehearse

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llmjson"
	"github.com/forgen-team/chiron/internal/pseudo"
)

// Contracts name the prompt/response shapes (fakeai picks its answer by them).
const (
	ContractBranches = "chiron.branches.v1"
	ContractPractice = "chiron.practice.v1"
	ContractCoach    = "chiron.coach.v1"
)

// Branch limits.
const (
	MinBranches = 3 // 갈래 생성: 3~4개
	MaxBranches = 4
	// [제안값] 갈래 요약·예시 대답 길이. 화면 한 줄·말풍선 하나에 들어가는 정도.
	MaxSummaryRunes = 120
	MaxReplyRunes   = 400
)

// ErrUnusableReply: the model answered but the reply breaks the contract.
var ErrUnusableReply = errors.New("rehearse: unusable model reply")

// personaRules is 주입 구조의 [규칙], shared by every persona prompt.
const personaRules = `규칙
1. 알려진 것(known)에 기대는 갈래는 basis 에 그 가설의 hypothesis_id 를 단다.
2. 모르는 축(unknown)이 상황에 걸리면, 그 축에 대해 서로 다른 방향의 갈래를 최소 1개 더 만든다(from_unknown=true, basis 에는 그 axis_key 만). 모르는 것을 그럴듯하게 채우지 않는다.
3. 일반적인 직장인·개발자 고정관념, 이름·나이·성별에서 오는 추측을 쓰지 않는다. 성격 유형 라벨(MBTI 등)과 진단명을 쓰지 않는다.
4. 감정을 단정하지 않는다. 말과 행동으로만 묘사한다.
5. known 의 가설에는 강점(polarity "strength")과 주의할 점(polarity "caution", 약점·위험)이 있다. 주의할 점도 승인된 근거다: 상황에 걸리면 그 행동이 나오는 반응을 빼지 않는다(쉬운 상대만 연기하지 않는다). 주의할 점은 인용된 말·행동 그대로 쓰고 부풀리거나 지어내지 않는다.
사람·회사 이름은 ⟦P3⟧ 같은 토큰으로 바뀌어 있다. 토큰은 그대로 두고 새 토큰을 만들지 않는다.`

const branchesSystem = `너는 팀장이 팀원 %s 와의 대화를 대비하도록 돕는 도구다. 계약: ` + ContractBranches + `.
너는 %s 의 반응을 '예측'하는 것이 아니라, 사용자가 대비할 수 있도록 가능한 반응 갈래를 만든다.
입력 JSON 의 known 은 승인된 근거로 세운 가설(확신도·근거 등급 수·인용), unknown 은 근거가 없는 축과 조건이다.

` + personaRules + `
6. 갈래는 branch_count 개(3~4개)를 가능성 순으로 낸다. rank 1 은 확신도 높은 근거에 가장 많이 기대는 갈래로 한다.
   known 에 주의할 점 가설이 있으면 그중 상황에 가장 가까운 것에 기대는 갈래를 최소 1개 낸다(basis 에 그 hypothesis_id).
7. summary 는 반응을 한 문장(최대 120자)으로, sample_reply 는 그 갈래에서 %s 가 할 법한 첫마디(최대 400자)로 쓴다.

출력은 아래 모양의 JSON 하나만 낸다. 설명·주석·다른 필드를 붙이지 않는다.
{"branches":[{"rank":1,"summary":"…","sample_reply":"…","basis":[{"axis_key":"…","hypothesis_id":"…"}],"from_unknown":false}]}`

// branchesEN: for English output the summary and sample-reply limits double
// (extract.OverLength measures text without Hangul that way).
var branchesEN = append(extract.LimitPair(MaxSummaryRunes), extract.LimitPair(MaxReplyRunes)...)

type branchesInput struct {
	Contract    string        `json:"contract"`
	Member      string        `json:"member"`
	Situation   string        `json:"situation"`
	Known       []KnownAxis   `json:"known"`
	Unknown     []UnknownItem `json:"unknown"`
	BranchCount int           `json:"branch_count"`
}

// branchesPrompt renders one generation call from pseudonymized texts: p[0]
// is the situation, the rest the injection texts.
func branchesPrompt(token string, inj Injection, p []string) (string, string, error) {
	pinj := inj.WithTexts(p[1:])
	body, err := json.MarshalIndent(branchesInput{Contract: ContractBranches, Member: token, Situation: p[0],
		Known: pinj.Known, Unknown: pinj.Unknown, BranchCount: inj.WantBranches()}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("rehearse: marshal input: %w", err)
	}
	system := i18n.AIPrompt(i18n.AILang(), fmt.Sprintf(branchesSystem, token, token, token), branchesEN...)
	return system, "아래 입력으로 가능한 반응 갈래를 정해진 JSON 하나만 답하세요.\n\n" + string(body), nil
}

type wireBasis struct {
	AxisKey      string `json:"axis_key"`
	HypothesisID string `json:"hypothesis_id"`
}

type wireBranch struct {
	Rank        int         `json:"rank"`
	Summary     string      `json:"summary"`
	SampleReply string      `json:"sample_reply"`
	Basis       []wireBasis `json:"basis"`
	FromUnknown bool        `json:"from_unknown"`
}

// Basis is one stored basis entry (rehearsal_branches.basis).
type Basis struct {
	AxisKey      string   `json:"axisKey"`
	HypothesisID string   `json:"hypothesisId,omitempty"`
	EvidenceIDs  []string `json:"evidenceIds"`
}

// Branch is a validated branch with tokens restored.
type Branch struct {
	Rank        int
	Summary     string
	SampleReply string
	Basis       []Basis
	FromUnknown bool
}

// ParseBranches validates the reply: 3~4 usable branches, basis ids that
// were injected (made-up ids dropped), no label/diagnosis/emotion judgment in
// summaries, and rank 1 moved back when it has no hypothesis basis.
func ParseBranches(reply string, inj Injection, table pseudo.Table) ([]Branch, error) {
	w, err := llmjson.TryParseJSON[struct {
		Branches []wireBranch `json:"branches"`
	}](reply)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnusableReply, err)
	}
	sort.SliceStable(w.Branches, func(i, j int) bool { return w.Branches[i].Rank < w.Branches[j].Rank })
	out := []Branch{}
	for _, wb := range w.Branches {
		if b, ok := validBranch(wb, inj, table); ok && len(out) < MaxBranches {
			out = append(out, b)
		}
	}
	if len(out) < MinBranches {
		return nil, fmt.Errorf("%w: %d usable branches", ErrUnusableReply, len(out))
	}
	out = rankBasisFirst(out)
	for i := range out {
		out[i].Rank = i + 1
	}
	return out, nil
}

func validBranch(wb wireBranch, inj Injection, table pseudo.Table) (Branch, bool) {
	summary := restore(wb.Summary, table)
	sample := restore(wb.SampleReply, table)
	if summary == "" || sample == "" || extract.OverLength(summary, MaxSummaryRunes) || extract.OverLength(sample, MaxReplyRunes) {
		return Branch{}, false
	}
	if extract.AgentTextViolation(summary) != "" || extract.HasLabelOrDiagnosis(sample) {
		return Branch{}, false
	}
	b := Branch{Summary: summary, SampleReply: sample, FromUnknown: wb.FromUnknown, Basis: []Basis{}}
	for _, wbs := range wb.Basis {
		if a, h, ok := inj.hypothesis(wbs.HypothesisID); ok {
			b.Basis = append(b.Basis, Basis{AxisKey: a.Key, HypothesisID: h.ID, EvidenceIDs: nonNil(h.EvidenceIDs)})
		} else if wbs.HypothesisID == "" && inj.isUnknownAxis(wbs.AxisKey) {
			b.Basis = append(b.Basis, Basis{AxisKey: wbs.AxisKey, EvidenceIDs: []string{}})
			b.FromUnknown = true
		}
	}
	return b, true
}

// rankBasisFirst moves a rank-1 branch without hypothesis basis behind the
// first branch that has one ("basis 가 비었는데 rank 1 이면 순위를 뒤로 민다").
func rankBasisFirst(bs []Branch) []Branch {
	if hasHypothesis(bs[0]) {
		return bs
	}
	for i := 1; i < len(bs); i++ {
		if hasHypothesis(bs[i]) {
			moved := append([]Branch{bs[i]}, bs[:i]...)
			return append(moved, bs[i+1:]...)
		}
	}
	return bs
}

func hasHypothesis(b Branch) bool {
	for _, x := range b.Basis {
		if x.HypothesisID != "" {
			return true
		}
	}
	return false
}

// restore turns tokens back into names; unknown or broken tokens stay.
func restore(s string, table pseudo.Table) string {
	return strings.TrimSpace(pseudo.Restore(i18n.NeutralPronouns(strings.TrimSpace(s)), table).Text)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return append([]string{}, s...)
}
