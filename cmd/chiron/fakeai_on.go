//go:build chiron_fakeai

package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/feedbackdraft"
	"github.com/forgen-team/chiron/internal/judgecheck"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/rehearse"
)

// Test-only fake AI for end-to-end runs without using the owner's Claude
// subscription. It exists only in binaries built with -tags chiron_fakeai and
// is used only when CHIRON_FAKE_AI=1 is also set; `make build` never has it.
func withFake(real aisend.Generator) aisend.Generator {
	if os.Getenv("CHIRON_FAKE_AI") != "1" {
		return real
	}
	log.Printf("[warning] using the test-only fake AI (CHIRON_FAKE_AI=1, -tags chiron_fakeai); the real Claude is not called")
	return fakeAI{}
}

type fakeAI struct{}

// Create answers by the contract named in the system prompt: rehearsal
// branches, a practice line, coach comments, or (default) extraction.
func (fakeAI) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	switch {
	case strings.Contains(req.System, rehearse.ContractBranches):
		return fakeBranches(req)
	case strings.Contains(req.System, rehearse.ContractPractice):
		return fakeJSON(map[string]any{"reply": "음, 그 이유를 조금 더 듣고 싶어요. 어떤 부분이 걸리셨어요?"})
	case strings.Contains(req.System, judgecheck.ContractVersion):
		return fakeJudge(req)
	case strings.Contains(req.System, feedbackdraft.ContractVersion):
		return fakeFeedbackDraft(req)
	case strings.Contains(req.System, portrait.ContractVersion):
		return fakePortrait(req)
	case strings.Contains(req.System, rehearse.ContractCoach):
		return fakeJSON(map[string]any{"comments": []string{"첫마디에 바꾸려는 이유를 한 문장으로 먼저 말해 보세요.", "끝을 질문으로 맺어 상대가 의견을 말할 자리를 두세요."}})
	}
	return fakeExtract(req)
}

// fakeExtract answers the extraction contract from the note it was sent: the
// first sentence as a real quote, plus one made-up quote the server must drop.
func fakeExtract(req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in struct {
		Note string `json:"note"`
	}
	if at := strings.Index(req.User, "{"); at >= 0 {
		if err := json.Unmarshal([]byte(req.User[at:]), &in); err != nil {
			return llm.MessagesResult{}, &llm.LLMError{Message: "fake: bad prompt", Err: llm.ErrServerError, Code: "fake_bad_prompt"}
		}
	}
	first := in.Note
	if cut := strings.IndexAny(first, ".\n"); cut > 0 {
		first = first[:cut]
	}
	first = strings.TrimSpace(first)
	if r := []rune(first); len(r) > 150 {
		first = string(r[:150])
	}
	reply := map[string]any{
		"candidates": []map[string]any{
			{"axis_key": "blocked", "mode": "said", "grade": "G2", "quote": first, "situation": nil, "behavior": "혼자 오래 붙잡는다",
				"relation": "new", "hypothesis_id": nil, "proposed_statement": "막힌 일이 있을 때 반나절은 혼자 붙잡는다",
				"user_interpretation": false, "sensitive": []string{}, "scenario_id": nil},
			{"axis_key": "feedback", "mode": "said", "grade": "G4", "quote": "기록에 없는 지어낸 인용입니다", "situation": nil, "behavior": nil,
				"relation": "new", "hypothesis_id": nil, "proposed_statement": nil, "user_interpretation": false, "sensitive": []string{}, "scenario_id": nil},
		},
		"unanswered_axes":  []string{},
		"state_candidates": []any{},
	}
	return fakeJSON(reply)
}

// fakeBranches leans rank 1 on the first injected hypothesis (if any), adds an
// unknown-axis branch and one with a made-up hypothesis id the server drops.
func fakeBranches(req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in struct {
		Known []struct {
			AxisKey    string `json:"axis_key"`
			Hypotheses []struct {
				ID string `json:"id"`
			} `json:"hypotheses"`
		} `json:"known"`
		Unknown []struct {
			AxisKey string `json:"axis_key"`
		} `json:"unknown"`
	}
	if at := strings.Index(req.User, "{"); at >= 0 {
		if err := json.Unmarshal([]byte(req.User[at:]), &in); err != nil {
			return llm.MessagesResult{}, &llm.LLMError{Message: "fake: bad prompt", Err: llm.ErrServerError, Code: "fake_bad_prompt"}
		}
	}
	basis := []map[string]string{}
	if len(in.Known) > 0 && len(in.Known[0].Hypotheses) > 0 {
		basis = append(basis, map[string]string{"axis_key": in.Known[0].AxisKey, "hypothesis_id": in.Known[0].Hypotheses[0].ID})
	}
	unknown := []map[string]string{}
	if len(in.Unknown) > 0 {
		unknown = append(unknown, map[string]string{"axis_key": in.Unknown[0].AxisKey})
	}
	branch := func(rank int, summary, sample string, b []map[string]string, fromUnknown bool) map[string]any {
		return map[string]any{"rank": rank, "summary": summary, "sample_reply": sample, "basis": b, "from_unknown": fromUnknown}
	}
	return fakeJSON(map[string]any{"branches": []any{
		branch(1, "이유와 사례를 먼저 묻는다", "왜 바꿔야 하는지 예를 들어 주실 수 있어요?", basis, false),
		branch(2, "일부만 받아들이고 마감 뒤로 미루자고 한다", "마감이 있으니 큰 부분은 다음 주에 하면 어떨까요?", []map[string]string{{"axis_key": "feedback", "hypothesis_id": "made-up"}}, false),
		branch(3, "짧게 알겠다고 하고 혼자 고민한다", "알겠습니다. 한번 볼게요.", []map[string]string{}, false),
		branch(4, "바꾸지 않겠다고 분명히 말한다", "지금 설계가 맞다고 생각해요.", unknown, true),
	}})
}

func fakeJSON(v any) (llm.MessagesResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return llm.MessagesResult{}, err
	}
	return llm.MessagesResult{Text: string(b), Model: "fake", StopReason: "end_turn", LatencyMs: 1}, nil
}

// fakeJudge answers the judge-check contract from what it was sent: for the
// first judgment, the first Slack message as contradicting, the second as
// supporting and the first evidence quote as supporting — plus a made-up quote
// and a bad verdict the server must drop.
func fakeJudge(req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in judgecheck.Input
	if at := strings.Index(req.User, "{"); at >= 0 {
		if err := json.Unmarshal([]byte(req.User[at:]), &in); err != nil {
			return llm.MessagesResult{}, &llm.LLMError{Message: "fake: bad prompt", Err: llm.ErrServerError, Code: "fake_bad_prompt"}
		}
	}
	findings := []map[string]any{}
	add := func(verdict, source, ref, quote, reason string) {
		findings = append(findings, map[string]any{"judgment": "j1", "verdict": verdict, "source": source, "ref": ref, "quote": quote, "reason": reason})
	}
	if len(in.Messages) > 0 {
		add("contradicts", "slack", in.Messages[0].Ref, fakeQuote(in.Messages[0].Text), "압박이 있는 날에도 진행 상황을 먼저 알렸다고 쓰여 있음")
	}
	if len(in.Messages) > 1 {
		add("supports", "slack", in.Messages[1].Ref, fakeQuote(in.Messages[1].Text), "막히면 바로 묻지 않고 오후로 미룬다고 씀")
	}
	if len(in.Evidence) > 0 {
		add("supports", "evidence", in.Evidence[0].Ref, fakeQuote(in.Evidence[0].Quote), "")
	}
	add("supports", "slack", "m1", "기록에 없는 지어낸 인용입니다", "")
	add("maybe", "slack", "m1", "아무거나", "")
	return fakeJSON(map[string]any{"findings": findings})
}

// fakeQuote is the text up to its first full stop (a real part of it).
func fakeQuote(text string) string {
	if cut := strings.IndexAny(text, ".\n"); cut > 0 {
		text = text[:cut]
	}
	return strings.TrimSpace(text)
}

// fakeFeedbackDraft answers the feedback-draft contract: one SBI item per
// evidence (its quote as the quote), plus one item without evidence and one
// with a judging behaviour that the server must drop.
func fakeFeedbackDraft(req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in feedbackdraft.Input
	if at := strings.Index(req.User, "{"); at >= 0 {
		if err := json.Unmarshal([]byte(req.User[at:]), &in); err != nil {
			return llm.MessagesResult{}, &llm.LLMError{Message: "fake: bad prompt", Err: llm.ErrServerError, Code: "fake_bad_prompt"}
		}
	}
	items := []map[string]any{}
	for i, e := range in.Evidence {
		if i >= 3 {
			break
		}
		behavior := e.Behavior
		if behavior == "" {
			behavior = fakeQuote(e.Quote)
		}
		items = append(items, map[string]any{"evidence": []string{e.Ref}, "situation": e.AxisLabel + " 이야기를 나눈 자리에서",
			"behavior": behavior, "impact": "다음 일정이 하루 당겨졌다", "quote": fakeQuote(e.Quote)})
	}
	items = append(items,
		map[string]any{"evidence": []string{}, "situation": "근거 없음", "behavior": "지어낸 행동", "impact": nil, "quote": "아무거나"},
		map[string]any{"evidence": []string{"e1"}, "situation": "회의에서", "behavior": "성실하다", "impact": nil, "quote": "아무거나"})
	return fakeJSON(map[string]any{"items": items})
}

// fakePortrait answers the portrait contract: a label and a 잘 맞는 것 line on
// the axis of each of the first evidence (at most two), feedback and push on
// the first, plus one line without evidence and one judging label that the
// server must drop.
func fakePortrait(req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in portrait.Input
	if at := strings.Index(req.User, "{"); at >= 0 {
		if err := json.Unmarshal([]byte(req.User[at:]), &in); err != nil {
			return llm.MessagesResult{}, &llm.LLMError{Message: "fake: bad prompt", Err: llm.ErrServerError, Code: "fake_bad_prompt"}
		}
	}
	labels, works, seen := []map[string]any{}, []map[string]any{}, map[string]bool{}
	for _, e := range in.Evidence {
		if seen[e.Axis] || len(labels) >= 2 {
			continue
		}
		seen[e.Axis] = true
		labels = append(labels, map[string]any{"axis": e.Axis, "text": "근거로 본 행동 " + strconv.Itoa(len(labels)+1)})
		works = append(works, map[string]any{"axis": e.Axis, "text": "근거에 있는 방식으로 먼저 물어보기", "evidence": []string{e.Ref}})
	}
	first := ""
	if len(in.Evidence) > 0 {
		first = in.Evidence[0].Ref
		labels = append(labels, map[string]any{"axis": in.Evidence[0].Axis, "text": "성실하다"})
		works = append(works, map[string]any{"axis": in.Evidence[0].Axis, "text": "근거 없는 줄", "evidence": []string{}})
	}
	return fakeJSON(map[string]any{
		"labels": labels, "line": "근거로 본 행동을 한 줄로", "works": works, "avoid": []any{},
		"feedback": map[string]any{"where": "private", "how": "question", "medium": "written", "note": "1:1 에서 글로 먼저", "evidence": []string{first}},
		"push":     map[string]any{"title": "다음에 맡길 일", "body": "근거에 나온 일을 조금 더 크게", "evidence": []string{first}},
	})
}
