package aisend

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

type fakeGen struct {
	reqs  []llm.MessagesRequest
	reply string
	err   error
}

func (f *fakeGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return llm.MessagesResult{}, f.err
	}
	return llm.MessagesResult{Text: f.reply, Model: "fake"}, nil
}

type fakeDict struct{ d pseudo.Dict }

func (f fakeDict) PseudonymDict(context.Context) (pseudo.Dict, error) { return f.d, nil }

// fakeLog keeps the rows by index ("call-1" is calls[0]); err fails every insert.
type fakeLog struct {
	calls []store.AICall
	err   error
}

func (f *fakeLog) RecordAICall(_ context.Context, c store.AICall) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.calls = append(f.calls, c)
	return fmt.Sprintf("call-%d", len(f.calls)), nil
}

func (f *fakeLog) FinishAICall(_ context.Context, id string, c store.AICall) error {
	var i int
	if _, err := fmt.Sscanf(id, "call-%d", &i); err != nil || i < 1 || i > len(f.calls) || f.calls[i-1].Status != store.AICallPending {
		return store.ErrNotFound
	}
	f.calls[i-1] = c
	return nil
}

var dict = pseudo.Dict{Entries: []pseudo.Entry{
	{Kind: pseudo.KindPerson, MemberID: "m1", Surface: "김지은", Token: "⟦P1⟧", Display: "김지은"},
	{Kind: pseudo.KindPerson, MemberID: "m1", Surface: "지은", Token: "⟦P1⟧", Display: "김지은"},
}}

func newTestSender(gen Generator) (*Sender, *fakeLog) {
	log := &fakeLog{}
	return New(gen, fakeDict{dict}, log), log
}

func passThrough(p []string) (Prompt, error) {
	return Prompt{System: "기록에서 근거를 뽑는다.", User: strings.Join(p, "\n")}, nil
}

func TestSendPseudonymizesAndLogsWithoutRealNames(t *testing.T) {
	gen := &fakeGen{reply: `{"ok":"⟦P1⟧"}`}
	s, log := newTestSender(gen)
	reply, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, MemberID: "m1", SourceKind: "meeting", SourceID: "mt1",
		Inputs: []string{"지은이가 반나절 혼자 붙잡았다. 박지은은 바로 물었다."}, Build: passThrough})
	if err != nil {
		t.Fatal(err)
	}
	if len(gen.reqs) != 1 || strings.Contains(gen.reqs[0].User, "지은") {
		t.Fatalf("sent %+v", gen.reqs)
	}
	if len(log.calls) != 1 {
		t.Fatalf("log %+v", log.calls)
	}
	c := log.calls[0]
	for _, field := range []string{c.SentText, c.LeakCheck, *c.ResponseText} {
		if strings.Contains(field, "지은") {
			t.Fatalf("real name in ai_calls: %q", field)
		}
	}
	if c.Status != store.AICallOK || *c.SourceID != "mt1" || !strings.Contains(c.LeakCheck, `"surname_joined"`) {
		t.Fatalf("call %+v", c)
	}
	if reply.Table["⟦P1⟧"] != "김지은" || len(reply.Joined) != 1 || reply.Joined[0].Text != "박지은" {
		t.Fatalf("reply %+v", reply)
	}
	if got := pseudo.Restore(reply.Text, reply.Table).Text; got != `{"ok":"김지은"}` {
		t.Fatalf("restore %q", got)
	}
}

func TestSendNeverSendsOnHoldOrLeak(t *testing.T) {
	tests := []struct {
		name   string
		inputs []string
		build  func([]string) (Prompt, error)
		status string
		hold   bool
	}{
		{"unregistered name in input", []string{"박민수님이 리뷰를 미뤘다"}, passThrough, store.AICallHeld, true},
		{"build smuggles the raw note", []string{"지은이가 말했다"},
			func([]string) (Prompt, error) { return Prompt{User: "지은이가 말했다"}, nil }, store.AICallBlocked, false},
		{"build adds an unregistered name", []string{"질문 목록을 만든다"},
			func(p []string) (Prompt, error) { return Prompt{User: p[0] + " 최수민님"}, nil }, store.AICallHeld, true},
		{"email in the system prompt", []string{"기록"},
			func(p []string) (Prompt, error) { return Prompt{System: "a@b.com", User: p[0]}, nil }, store.AICallBlocked, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen := &fakeGen{reply: "{}"}
			s, log := newTestSender(gen)
			_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: tc.inputs, Build: tc.build})
			var hold *HoldError
			var blocked *BlockedError
			if tc.hold && !errors.As(err, &hold) || !tc.hold && !errors.As(err, &blocked) {
				t.Fatalf("err %v", err)
			}
			if len(gen.reqs) != 0 {
				t.Fatalf("sent anyway: %+v", gen.reqs)
			}
			if len(log.calls) != 1 || log.calls[0].Status != tc.status || log.calls[0].SentText != "" ||
				strings.ContainsAny(log.calls[0].LeakCheck, "가나다라마바사아자차카타파하민수지은") {
				t.Fatalf("log %+v", log.calls)
			}
		})
	}
}

func TestSendHoldListsEveryCandidate(t *testing.T) {
	s, _ := newTestSender(&fakeGen{})
	_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"박민수님", "Jane Doe 와 회의"}, Build: passThrough})
	var hold *HoldError
	if !errors.As(err, &hold) || len(hold.Candidates) != 2 {
		t.Fatalf("err %v %+v", err, hold)
	}
}

func TestSendRecordsModelFailure(t *testing.T) {
	gen := &fakeGen{err: &llm.LLMError{Message: "x", Err: llm.ErrGenerationUnavailable, Code: "gateway_unreachable"}}
	s, log := newTestSender(gen)
	_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"지은 기록"}, Build: passThrough})
	if !IsUnavailable(err) || ErrorCode(err) != "gateway_unreachable" {
		t.Fatalf("err %v", err)
	}
	c := log.calls[0]
	if c.Status != store.AICallFailed || *c.ErrorCode != "gateway_unreachable" || c.ResponseText != nil || strings.Contains(c.SentText, "지은") {
		t.Fatalf("call %+v", c)
	}
}

func TestSendRejectsBadRequestsAndMissingClient(t *testing.T) {
	s, log := newTestSender(nil)
	if _, err := s.Send(context.Background(), Request{Purpose: "chat", Build: passThrough}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unknown purpose: %v", err)
	}
	if _, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"기록"}, Build: passThrough}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil client: %v", err)
	}
	if len(log.calls) != 0 {
		t.Fatalf("logged a call that was never sent: %+v", log.calls)
	}
}

func TestReplyAlignMapsToRaw(t *testing.T) {
	s, _ := newTestSender(&fakeGen{reply: "{}"})
	reply, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"지은이가 말했다"}, Build: passThrough})
	if err != nil {
		t.Fatal(err)
	}
	a, err := reply.Align(0)
	if err != nil {
		t.Fatal(err)
	}
	if s, e, ok := a.Span(0, len(reply.Inputs[0])); !ok || a.Source[s:e] != "지은이가 말했다" {
		t.Fatalf("span %v %q", ok, a.Source[s:e])
	}
}

// 기록 먼저: 보내는 순간에는 이미 pending 행이 DB 에 있다 — 그 뒤 프로세스가 죽어도 "나갔을 수 있음"이 남는다.
// 끝나면 같은 행이 결과(ok·응답)로 바뀌고, 행은 하나뿐이다.
func TestSendRecordsBeforeSending(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var during []store.AICall
	gen := &probeGen{reply: `{"ok":"⟦P1⟧"}`, probe: func() {
		calls, err := st.ListAICalls(ctx, 10)
		if err != nil {
			t.Error(err)
		}
		during = calls
	}}
	s := New(gen, fakeDict{dict}, st)
	reply, err := s.Send(ctx, Request{Purpose: PurposeExtract, Inputs: []string{"지은이가 말했다"}, Build: passThrough})
	if err != nil {
		t.Fatal(err)
	}
	if len(during) != 1 || during[0].Status != store.AICallPending || during[0].SentText != gen.sent || during[0].ResponseText != nil ||
		strings.Contains(during[0].SentText, "지은") {
		t.Fatalf("row while sending %+v (sent %q)", during, gen.sent)
	}
	after, err := st.ListAICalls(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].ID != during[0].ID || after[0].ID != reply.CallID || after[0].Status != store.AICallOK ||
		after[0].ResponseText == nil || *after[0].ResponseText != `{"ok":"⟦P1⟧"}` || after[0].Model == nil || *after[0].Model != "fake" {
		t.Fatalf("row after the reply %+v", after)
	}
}

// probeGen runs probe at the moment of sending (inside Create), then answers.
type probeGen struct {
	probe func()
	reply string
	err   error
	sent  string
}

func (g *probeGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.sent = outboundText(Prompt{System: req.System, User: req.User})
	g.probe()
	if g.err != nil {
		return llm.MessagesResult{}, g.err
	}
	return llm.MessagesResult{Text: g.reply, Model: "fake"}, nil
}

// 기록을 쓰지 못하면 보내지 않는다(기록 없이 나가는 전송 0).
func TestSendNotSentWhenRecordFails(t *testing.T) {
	gen := &fakeGen{reply: "{}"}
	log := &fakeLog{err: errors.New("disk full")}
	s := New(gen, fakeDict{dict}, log)
	_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"지은이가 말했다"}, Build: passThrough})
	if err == nil || IsModelError(err) {
		t.Fatalf("err %v", err)
	}
	if len(gen.reqs) != 0 {
		t.Fatalf("sent without a record: %+v", gen.reqs)
	}
}

// 보내는 중 실패하면 pending 행이 failed(오류 코드)로 바뀐다. 보류는 보내기 전이라 pending 없이 held 한 행뿐이다.
func TestSendUpdatesPendingOnFailureAndHold(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var during string
	gen := &probeGen{err: &llm.LLMError{Message: "x", Err: llm.ErrGenerationUnavailable, Code: "gateway_unreachable"}, probe: func() {
		calls, _ := st.ListAICalls(ctx, 10)
		if len(calls) == 1 {
			during = calls[0].Status
		}
	}}
	s := New(gen, fakeDict{dict}, st)
	if _, err := s.Send(ctx, Request{Purpose: PurposeExtract, Inputs: []string{"지은 기록"}, Build: passThrough}); !IsUnavailable(err) {
		t.Fatalf("err %v", err)
	}
	calls, err := st.ListAICalls(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if during != store.AICallPending || len(calls) != 1 || calls[0].Status != store.AICallFailed || calls[0].ErrorCode == nil ||
		*calls[0].ErrorCode != "gateway_unreachable" || calls[0].ResponseText != nil {
		t.Fatalf("during %q, rows %+v", during, calls)
	}

	gen.probe = func() { t.Error("held text was sent") }
	var hold *HoldError
	if _, err := s.Send(ctx, Request{Purpose: PurposeExtract, Inputs: []string{"박민수님이 말했다"}, Build: passThrough}); !errors.As(err, &hold) {
		t.Fatalf("err %v", err)
	}
	calls, err = st.ListAICalls(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0].Status != store.AICallHeld || calls[0].SentText != "" || calls[1].Status != store.AICallFailed {
		t.Fatalf("rows %+v", calls)
	}
}
