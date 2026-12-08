// Package aisend is the single entry point for every call to an external
// model ("외부 전송은 모두 누락 검사를 거친다(전송 함수 단일 진입점)").
//
// Send pseudonymizes the caller's raw texts, lets the caller build the prompt
// from the pseudonymized texts only, runs the leak check again on the final
// outbound text, and sends only when both checks pass. Every attempt is
// logged in ai_calls: what was sent (pseudonymized), the finding kinds, the
// reply — or, for a held or blocked attempt, that nothing was sent. The row of
// a send is written before the text goes out (status pending) and updated with
// the result; if that write fails nothing is sent, and a pending row a killed
// run left behind shows as interrupted after the next start.
//
// The generation client is handed to New and kept unexported, so no other
// package can reach the model without going through Send (cmd/chiron builds
// the client and gives it only to this package; boundary_test.go checks that
// no other package imports the llm/claudecli clients).
package aisend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// Purpose is ai_calls.purpose.
type Purpose string

const (
	PurposeExtract          Purpose = "extract"
	PurposeScenarioRephrase Purpose = "scenario_rephrase"
	PurposePersona          Purpose = "persona"
	PurposeCoach            Purpose = "coach"
	PurposeHypothesis       Purpose = "hypothesis"
	// PurposeJudgeCheck: 내 판단을 근거·슬랙 메시지와 맞춰 보기(010, internal/judgecheck).
	PurposeJudgeCheck Purpose = "judge_check"
	// PurposeCXLink: CX 채널 글 ↔ 기능 후보와 종류(016, internal/cxfeedback).
	PurposeCXLink Purpose = "cx_link"
	// PurposeFeedbackDraft: 승인한 근거로 SBI 피드백 초안 쓰기(저장 없음, internal/feedbackdraft).
	PurposeFeedbackDraft Purpose = "feedback_draft"
	// PurposePortrait: 승인한 근거로 성향 표현(라벨·대하는 법·피드백 주는 법·밀어줄 방향) 초안(022, internal/portrait).
	PurposePortrait Purpose = "portrait"
)

func (p Purpose) valid() bool {
	switch p {
	case PurposeExtract, PurposeScenarioRephrase, PurposePersona, PurposeCoach, PurposeHypothesis, PurposeJudgeCheck, PurposeCXLink, PurposeFeedbackDraft, PurposePortrait:
		return true
	}
	return false
}

// Generator is the model client (claudecli.Client standalone, llm.ClaudeGatewayClient in Witems).
type Generator interface {
	Create(ctx context.Context, apiKey string, req llm.MessagesRequest) (llm.MessagesResult, error)
}

// Dictionary loads the pseudonym dictionary for each call (fresh, so a name
// registered from the hold dialog applies to the retry).
type Dictionary interface {
	PseudonymDict(ctx context.Context) (pseudo.Dict, error)
}

// CallLog stores ai_calls rows.
type CallLog interface {
	RecordAICall(ctx context.Context, c store.AICall) (string, error)
	FinishAICall(ctx context.Context, id string, c store.AICall) error
}

// MaskedWordLog keeps the words a call masked (가린 낱말, local only) so the
// owner can later register them as names or mark them as not names.
type MaskedWordLog interface {
	RecordMaskedWords(ctx context.Context, words []string) error
}

// Prompt is the outbound text pair.
type Prompt struct {
	System string
	User   string
}

// Request is one outbound call. Inputs are raw texts (they may hold real
// names); Build receives them pseudonymized, in the same order, and must
// build the prompt from those only.
type Request struct {
	Purpose    Purpose
	MemberID   string
	SourceKind string
	SourceID   string
	Inputs     []string
	Build      func(pseudonymized []string) (Prompt, error)
	// MaskUnknown: name candidates outside the dictionary are masked (⟦X1⟧)
	// instead of holding the send — for calls nobody waits on (자동 수집·자동 초안,
	// 설계 결정 19). Leaks (dictionary surface, contact patterns) still stop it.
	MaskUnknown bool
	Model       string
	Timeout     time.Duration
}

// Reply is a sent call's result. Text is the raw (pseudonymized) reply; turn
// tokens back with pseudo.Restore(…, Table). Joined holds the informational
// surname_joined findings (real text — for the local approval screen only).
type Reply struct {
	CallID string
	Text   string
	Prompt Prompt
	Inputs []string
	Table  pseudo.Table
	Joined []pseudo.Finding

	raw  []string
	dict pseudo.Dict
}

// Align maps spans of the pseudonymized Inputs[i] back to the raw input (재대조).
func (r Reply) Align(i int) (pseudo.Alignment, error) {
	if i < 0 || i >= len(r.raw) {
		return pseudo.Alignment{}, fmt.Errorf("%w: input %d", ErrInvalidRequest, i)
	}
	return pseudo.Align(r.raw[i], r.Inputs[i], r.dict)
}

var (
	// ErrUnavailable: no generation client in this build or mode.
	ErrUnavailable = errors.New("aisend: no AI client")
	// ErrInvalidRequest: the caller's request is malformed (a bug, not user input).
	ErrInvalidRequest = errors.New("aisend: invalid request")
)

// HoldError: unregistered name candidates; nothing was sent (전송 보류).
// Candidates carry the real text so the owner can register or except them.
type HoldError struct{ Candidates []pseudo.Finding }

func (e *HoldError) Error() string {
	return fmt.Sprintf("aisend: held, %d name candidate(s)", len(e.Candidates))
}
func (e *HoldError) Unwrap() error { return pseudo.ErrHold }

// BlockedError: an identifier was left or the dictionary is unusable; nothing was sent (전송 중단).
type BlockedError struct {
	Findings []pseudo.Finding
	Err      error
}

func (e *BlockedError) Error() string { return "aisend: blocked: " + e.Err.Error() }
func (e *BlockedError) Unwrap() error { return e.Err }

// Sender holds the only reference to the generation client.
type Sender struct {
	gen  Generator
	dict Dictionary
	log  CallLog
}

// New builds the sender. gen may be nil (no AI available): Send then fails
// with ErrUnavailable after the checks, without sending.
func New(gen Generator, dict Dictionary, log CallLog) *Sender {
	return &Sender{gen: gen, dict: dict, log: log}
}

// Send pseudonymizes, checks, sends and logs one call. It never sends when
// Pseudonymize or the final Check/Gate reports anything but informational
// findings (fail closed): pseudo returns its text even on hold, so the
// decision is taken from the error and findings, never from the text.
func (s *Sender) Send(ctx context.Context, req Request) (Reply, error) {
	if !req.Purpose.valid() || req.Build == nil {
		return Reply{}, fmt.Errorf("%w: purpose %q", ErrInvalidRequest, req.Purpose)
	}
	dict, err := s.dict.PseudonymDict(ctx)
	if err != nil {
		return Reply{}, fmt.Errorf("aisend: load dictionary: %w", err)
	}
	var masker *pseudo.Masker
	if req.MaskUnknown {
		masker = pseudo.NewMasker()
	}
	reply, findings, err := pseudonymizeAll(req.Inputs, dict, masker)
	if err != nil {
		return Reply{}, s.refuse(ctx, req, findings, err)
	}
	prompt, err := req.Build(reply.Inputs)
	if err != nil {
		return Reply{}, fmt.Errorf("%w: build prompt: %v", ErrInvalidRequest, err)
	}
	prompt, sent, final, err := checkOutbound(prompt, withPromptVocabulary(dict.WithoutDirectory()), masker)
	if err != nil {
		return Reply{}, s.refuse(ctx, req, final, err)
	}
	reply.Prompt, reply.raw, reply.dict = prompt, req.Inputs, dict
	if masker != nil && len(masker.Words) > 0 {
		for t, w := range masker.Table {
			reply.Table[t] = w
		}
		s.recordMasked(ctx, masker.Words)
	}
	return s.deliver(ctx, req, reply, sent, maskedHits(masker))
}

// checkOutbound runs the final leak check on exactly what goes out. With a
// masker, a hold-only result (name candidates in the prompt's own text) is
// masked and checked again; anything else is refused as before.
func checkOutbound(p Prompt, dict pseudo.Dict, masker *pseudo.Masker) (Prompt, string, []pseudo.Finding, error) {
	sent := outboundText(p)
	final, err := pseudo.Check(sent, dict)
	if err == nil {
		err = pseudo.Gate(final)
	}
	if err != nil && masker != nil && errors.Is(err, pseudo.ErrHold) && pseudo.IsHoldOnly(final) {
		p = Prompt{System: masker.Mask(p.System, final), User: masker.Mask(p.User, final)}
		sent = outboundText(p)
		final, err = pseudo.Check(sent, dict)
		if err == nil {
			err = pseudo.Gate(final)
		}
	}
	return p, sent, final, err
}

// maskedHits are the leak-check hits of the masked words: token only, never the word.
func maskedHits(m *pseudo.Masker) []pseudo.Finding {
	if m == nil {
		return nil
	}
	out := []pseudo.Finding{}
	for t := range m.Table {
		out = append(out, pseudo.Finding{Kind: pseudo.FindingMasked, Token: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Token < out[j].Token })
	return out
}

// recordMasked keeps the masked words locally. A failed write is logged:
// the words are only a to-do list for the dictionary screen.
func (s *Sender) recordMasked(ctx context.Context, words []string) {
	ml, ok := s.log.(MaskedWordLog)
	if !ok {
		return
	}
	if err := ml.RecordMaskedWords(ctx, words); err != nil {
		log.Printf("aisend: record masked words: %v", err)
	}
}

// promptVocabulary are words of chiron's own prompts that the name-candidate
// rule reads as a name ("Big Five" = two capitalized words, extract 지시 1).
// [추정] 고정 프롬프트 낱말만 넣는다. 보류(이름 후보)만 풀고 사전·자동 제거 누락 검사는 그대로다.
var promptVocabulary = []string{"Big Five"}

func withPromptVocabulary(d pseudo.Dict) pseudo.Dict {
	d.Exceptions = append(append([]string{}, d.Exceptions...), promptVocabulary...)
	return d
}

// pseudonymizeAll runs Pseudonymize on every input and merges the tables. All
// inputs are checked even after a hold, so the dialog lists every candidate.
// With a masker, an input held only by name candidates is masked and checked again.
func pseudonymizeAll(inputs []string, dict pseudo.Dict, masker *pseudo.Masker) (Reply, []pseudo.Finding, error) {
	reply := Reply{Table: pseudo.Table{}, Inputs: make([]string, len(inputs))}
	var all []pseudo.Finding
	var firstErr error
	for i, in := range inputs {
		res, err := pseudo.Pseudonymize(in, dict)
		if err != nil && masker != nil && errors.Is(err, pseudo.ErrHold) && pseudo.IsHoldOnly(res.Findings) {
			res, err = maskInput(res, dict, masker)
		}
		all = append(all, res.Findings...)
		if err != nil {
			if firstErr == nil || !errors.Is(err, pseudo.ErrHold) {
				firstErr = err
			}
			continue
		}
		reply.Inputs[i] = res.Text
		for k, v := range res.Table {
			reply.Table[k] = v
		}
		for _, f := range res.Findings {
			if f.Kind == pseudo.FindingSurnameJoined {
				reply.Joined = append(reply.Joined, f)
			}
		}
	}
	if firstErr != nil {
		return Reply{}, all, firstErr
	}
	return reply, all, nil
}

// maskInput masks the hold findings of a pseudonymized input and checks the
// result again. The surname_joined notes of the first pass are kept.
func maskInput(res pseudo.Result, dict pseudo.Dict, masker *pseudo.Masker) (pseudo.Result, error) {
	masked := masker.Mask(res.Text, res.Findings)
	again, err := pseudo.Check(masked, dict)
	if err != nil {
		return res, err
	}
	joins := []pseudo.Finding{}
	for _, f := range res.Findings {
		if f.Kind == pseudo.FindingSurnameJoined {
			joins = append(joins, f)
		}
	}
	out := pseudo.Result{Text: masked, Table: res.Table, Findings: append(joins, again...)}
	return out, pseudo.Gate(out.Findings)
}

// outboundText is exactly what goes over the wire (and into ai_calls.sent_text).
func outboundText(p Prompt) string {
	return "[system]\n" + p.System + "\n\n[user]\n" + p.User
}

// refuse logs a held/blocked attempt without any text and returns the error.
func (s *Sender) refuse(ctx context.Context, req Request, findings []pseudo.Finding, cause error) error {
	status, out := store.AICallBlocked, error(&BlockedError{Findings: findings, Err: cause})
	if errors.Is(cause, pseudo.ErrHold) {
		status, out = store.AICallHeld, &HoldError{Candidates: holdFindings(findings)}
	}
	s.record(ctx, req, store.AICall{Status: status, LeakCheck: leakJSON(false, findings)})
	return out
}

func holdFindings(fs []pseudo.Finding) []pseudo.Finding {
	out := []pseudo.Finding{}
	for _, f := range fs {
		if f.Kind == pseudo.FindingNameCandidate || f.Kind == pseudo.FindingGlued {
			out = append(out, f)
		}
	}
	return out
}

// deliver writes the pending row first and sends only after it is stored
// (기록 먼저): if the process dies mid-send the row stays and the
// next start shows it as interrupted. The same row then gets the result.
func (s *Sender) deliver(ctx context.Context, req Request, reply Reply, sent string, masked []pseudo.Finding) (Reply, error) {
	if s.gen == nil {
		return Reply{}, ErrUnavailable
	}
	call := s.fill(req, store.AICall{SentText: sent, LeakCheck: leakJSON(true, append(append([]pseudo.Finding{}, reply.Joined...), masked...)), Status: store.AICallPending})
	id, err := s.log.RecordAICall(ctx, call)
	if err != nil {
		return Reply{}, fmt.Errorf("aisend: record before send (not sent): %w", err)
	}
	res, err := s.gen.Create(ctx, "", llm.MessagesRequest{
		System: reply.Prompt.System, User: reply.Prompt.User, Model: req.Model, Timeout: req.Timeout,
		Priority: llm.PriorityInteractive,
	})
	call.Status = store.AICallOK
	if res.Model != "" {
		call.Model = &res.Model
	}
	if res.LatencyMs > 0 {
		call.LatencyMs = &res.LatencyMs
	}
	if err != nil {
		call.Status = store.AICallFailed
		code := ErrorCode(err)
		call.ErrorCode = &code
	} else {
		call.ResponseText = &res.Text
	}
	// The text is already out: a canceled request must not keep the result from the log.
	if ferr := s.log.FinishAICall(context.WithoutCancel(ctx), id, call); ferr != nil {
		log.Printf("aisend: finish ai call %s (stays pending, shown as interrupted after restart): %v", id, ferr)
	}
	reply.CallID = id
	if err != nil {
		return Reply{}, err
	}
	reply.Text = res.Text
	return reply, nil
}

// record writes a row of an attempt that sent nothing (held or blocked). A
// failed write is logged, not returned: the caller's error says nothing was sent.
func (s *Sender) record(ctx context.Context, req Request, c store.AICall) {
	if _, err := s.log.RecordAICall(ctx, s.fill(req, c)); err != nil {
		log.Printf("aisend: record ai call: %v", err)
	}
}

// fill sets the request's purpose and source on a row.
func (s *Sender) fill(req Request, c store.AICall) store.AICall {
	c.Purpose = string(req.Purpose)
	c.MemberID = optional(req.MemberID)
	c.SourceKind = optional(req.SourceKind)
	c.SourceID = optional(req.SourceID)
	return c
}

// leakHit is a finding without its text: ai_calls must not hold real names.
type leakHit struct {
	Kind  pseudo.FindingKind `json:"kind"`
	Token string             `json:"token,omitempty"`
}

type leakCheck struct {
	Passed bool      `json:"passed"`
	Hits   []leakHit `json:"hits"`
}

func leakJSON(passed bool, fs []pseudo.Finding) string {
	lc := leakCheck{Passed: passed, Hits: []leakHit{}}
	for _, f := range fs {
		token := f.Token
		if f.Kind == pseudo.FindingPattern || f.Kind == pseudo.FindingDictLeak || f.Kind == pseudo.FindingSurnameJoined || f.Kind == pseudo.FindingMasked {
			lc.Hits = append(lc.Hits, leakHit{Kind: f.Kind, Token: token})
			continue
		}
		lc.Hits = append(lc.Hits, leakHit{Kind: f.Kind})
	}
	b, err := json.Marshal(lc)
	if err != nil {
		return `{"passed":false,"hits":[]}`
	}
	return string(b)
}

// ErrorCode is the stable failure code of a generation error ("" if none).
func ErrorCode(err error) string {
	var le *llm.LLMError
	if errors.As(err, &le) && le.Code != "" {
		return le.Code
	}
	switch {
	case errors.Is(err, ErrUnavailable):
		return "ai_unavailable"
	case errors.Is(err, context.DeadlineExceeded):
		return "client_timeout"
	}
	return "error"
}

// IsModelError: err came from the model call (not from storage or the caller).
func IsModelError(err error) bool {
	var le *llm.LLMError
	return errors.As(err, &le) || errors.Is(err, ErrUnavailable)
}

// IsUnavailable: the AI cannot be used at all right now (not installed, not
// logged in, gateway down) — the API answers 503, other failures 502.
func IsUnavailable(err error) bool {
	return errors.Is(err, ErrUnavailable) || errors.Is(err, llm.ErrGenerationUnavailable)
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
