package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// noteGen answers the extraction contract from the note it was sent: each
// sentence becomes a candidate on the given axis, plus one invented quote.
type noteGen struct {
	sent []string
	// quotes picks candidate quotes out of the sent (pseudonymized) note.
	quotes func(note string) []map[string]any
}

func (g *noteGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.sent = append(g.sent, req.System+req.User)
	var in struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	b, err := json.Marshal(map[string]any{"candidates": g.quotes(in.Note), "unanswered_axes": []string{}, "state_candidates": []any{}})
	return llm.MessagesResult{Text: string(b)}, err
}

func candidate(axis, quote string, extra map[string]any) map[string]any {
	c := map[string]any{"axis_key": axis, "mode": "said", "grade": "G2", "quote": quote, "situation": nil, "behavior": nil,
		"relation": "new", "hypothesis_id": nil, "proposed_statement": nil, "user_interpretation": false, "sensitive": []string{}, "scenario_id": nil}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

type fixture struct {
	st     *store.SQLiteStore
	svc    *Service
	gen    *noteGen
	member store.Member
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	m, err := st.CreateMember(ctx, store.NewMember{DisplayName: "김지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	gen := &noteGen{}
	return fixture{st: st, gen: gen, member: m, svc: &Service{Store: st, Sender: aisend.New(gen, st, st)}}
}

func (f fixture) meeting(t *testing.T, note string) store.Meeting {
	t.Helper()
	m, err := f.st.CreateMeetingRecord(context.Background(), f.member.ID, "2026-11-20T00:00:00.000Z", note)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const note = "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함. 요즘 병원에 다닌다고 함."

func TestExtractRestoresQuotesToTheOriginalAndDropsInventedOnes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.meeting(t, note)
	f.gen.quotes = func(n string) []map[string]any {
		first := n[:strings.Index(n, ".")]
		return []map[string]any{
			candidate("blocked", first, map[string]any{"proposed_statement": "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다"}),
			candidate("feedback", "기록에 없는 지어낸 인용", nil),
			candidate("stress_signs", "요즘 병원에 다닌다고 함", map[string]any{"sensitive": []string{"health"}}),
		}
	}
	out, err := f.svc.Extract(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out.Candidates != 2 || out.Notes.Rejected["quote_not_in_note"] != 1 {
		t.Fatalf("outcome %+v", out)
	}
	if strings.Contains(f.gen.sent[0], "지은") {
		t.Fatal("the real name was sent")
	}
	cands, err := f.st.ListMeetingCandidates(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := payloadOf(t, cands[0])
	if p.Quote != "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함" || !p.QuoteVerified || note[p.QuoteStart:p.QuoteEnd] != p.Quote {
		t.Fatalf("quote %+v", p)
	}
	if cands[0].State != store.CandidatePending || cands[1].State != store.CandidateDiscarded || !payloadOf(t, cands[1]).DefaultDiscard {
		t.Fatalf("states %s %s", cands[0].State, cands[1].State)
	}
	calls, err := f.st.ListAICalls(ctx, 10)
	if err != nil || len(calls) != 1 || strings.Contains(calls[0].SentText+calls[0].LeakCheck+*calls[0].ResponseText, "지은") {
		t.Fatalf("ai_calls %v %+v", err, calls)
	}
}

func payloadOf(t *testing.T, c store.Candidate) Payload {
	t.Helper()
	var p Payload
	if err := json.Unmarshal(c.Payload, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApproveUpdatesConfidenceAndUndoReverts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.meeting(t, note)
	f.gen.quotes = func(n string) []map[string]any {
		return []map[string]any{candidate("blocked", n[:strings.Index(n, ".")], map[string]any{"proposed_statement": "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다"})}
	}
	if _, err := f.svc.Extract(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	cands, _ := f.st.ListMeetingCandidates(ctx, m.ID)
	statement := "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다"
	c, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{Hypothesis: &store.NewHypothesis{Statement: statement}})
	if err != nil {
		t.Fatal(err)
	}
	if c.State != store.CandidateApproved || c.Decision == nil || c.Decision.EvidenceID == "" || c.Decision.HypothesisID == "" {
		t.Fatalf("approved %+v", c)
	}
	axis := blockedAxis(t, f)
	if axis.EvidenceCount != 1 || len(axis.Hypotheses) != 1 || axis.Hypotheses[0].Statement != statement ||
		axis.Evidence[0].Quote != "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함" || axis.Confidence != "low" {
		t.Fatalf("axis %+v", axis)
	}
	if _, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{}); err == nil {
		t.Fatal("approved twice")
	}
	if _, err := f.svc.Undo(ctx, m.ID, cands[0].ID); err != nil {
		t.Fatal(err)
	}
	if axis := blockedAxis(t, f); axis.EvidenceCount != 0 || len(axis.Hypotheses) != 0 {
		t.Fatalf("after undo %+v", axis)
	}
}

func blockedAxis(t *testing.T, f fixture) store.AxisView {
	t.Helper()
	axes, err := f.st.MemberProfile(context.Background(), f.member.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range axes {
		if a.Key == "blocked" {
			return a
		}
	}
	t.Fatal("no blocked axis")
	return store.AxisView{}
}

func TestApproveRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.meeting(t, "박지은은 리뷰를 먼저 묻는다. 요즘 병원에 다닌다고 함.")
	f.gen.quotes = func(n string) []map[string]any {
		return []map[string]any{
			candidate("feedback", n[:strings.Index(n, ".")], nil),
			candidate("stress_signs", "요즘 병원에 다닌다고 함", map[string]any{"sensitive": []string{"health"}}),
		}
	}
	out, err := f.svc.Extract(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Notes.Joined) != 1 || out.Notes.Joined[0].Text != "박지은" || out.Notes.Joined[0].Display != "김지은" {
		t.Fatalf("joined %+v", out.Notes.Joined)
	}
	cands, _ := f.st.ListMeetingCandidates(ctx, m.ID)
	if _, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{}); !errors.Is(err, ErrJoinsUnconfirmed) {
		t.Fatalf("approved before the surname join was confirmed: %v", err)
	}
	if _, err := f.svc.ConfirmJoins(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	invented := "지어낸 문장"
	if _, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{Edited: true, Quote: &invented}); !errors.Is(err, ErrQuoteNotInNote) {
		t.Fatalf("an edited quote outside the note was accepted: %v", err)
	}
	if _, err := f.svc.Approve(ctx, m.ID, cands[1].ID, Approval{Hypothesis: &store.NewHypothesis{Statement: "아플 때 쉰다"}}); err == nil {
		t.Fatal("a hypothesis was made from sensitive content")
	}
	if c, err := f.svc.Approve(ctx, m.ID, cands[1].ID, Approval{}); err != nil || c.State != store.CandidateApproved {
		t.Fatalf("a default-discarded candidate could not be approved: %v", err)
	}
}

func TestExtractHoldSendsNothingAndKeepsTheMeeting(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.meeting(t, "최민수님이 리뷰에서 지은이를 도왔다.")
	f.gen.quotes = func(string) []map[string]any { return []map[string]any{} }
	_, err := f.svc.Extract(ctx, m.ID)
	var hold *aisend.HoldError
	if !errors.As(err, &hold) || len(hold.Candidates) != 1 || hold.Candidates[0].Text != "최민수" {
		t.Fatalf("err %v", err)
	}
	if len(f.gen.sent) != 0 {
		t.Fatal("sent while held")
	}
	// 보류는 면담에 남는다(새로 고쳐도 이유가 보이게) — 상태는 그대로.
	held, _ := f.st.GetMeeting(ctx, m.ID)
	n, err := DecodeNotes(held.ExtractionNotes)
	if err != nil || n.Hold == nil || n.Hold.Code != HoldUnregistered || len(n.Hold.Findings) != 1 || n.Hold.Findings[0].Text != "최민수" {
		t.Fatalf("stored hold %+v %v", n.Hold, err)
	}
	if held.ExtractionState == nil || *held.ExtractionState != store.ExtractionNone {
		t.Fatalf("state changed by a hold: %v", held.ExtractionState)
	}
	if _, err := f.st.AddPseudonymException(ctx, "최민수"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Extract(ctx, m.ID); err != nil {
		t.Fatalf("retry after the exception: %v", err)
	}
	got, _ := f.st.GetMeeting(ctx, m.ID)
	if got.ExtractionState == nil || *got.ExtractionState != store.ExtractionDone {
		t.Fatalf("state %v", got.ExtractionState)
	}
	if n, _ := DecodeNotes(got.ExtractionNotes); n.Hold != nil {
		t.Fatalf("hold kept after a successful retry: %+v", n.Hold)
	}
}

// A hold on 다시 뽑기 keeps the earlier candidates and state reviewable, and
// only adds the hold to the notes.
func TestExtractHoldAfterDoneKeepsCandidates(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.meeting(t, note)
	f.gen.quotes = func(n string) []map[string]any {
		return []map[string]any{candidate("blocked", n[:strings.Index(n, ".")], nil)}
	}
	if _, err := f.svc.Extract(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	changed := note + " 최민수님과도 이야기함."
	if _, err := f.st.UpdateMeetingRecord(ctx, m.ID, store.MeetingPatch{RawNote: &changed}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Extract(ctx, m.ID); !errors.Is(err, pseudo.ErrHold) {
		t.Fatalf("want a hold, got %v", err)
	}
	got, _ := f.st.GetMeeting(ctx, m.ID)
	if got.ExtractionState == nil || *got.ExtractionState != store.ExtractionDone {
		t.Fatalf("state %v", got.ExtractionState)
	}
	n, _ := DecodeNotes(got.ExtractionNotes)
	if n.Hold == nil || n.CallID == "" {
		t.Fatalf("notes %+v", n)
	}
	if cands, _ := f.st.ListMeetingCandidates(ctx, m.ID); len(cands) != 1 {
		t.Fatalf("candidates %d", len(cands))
	}
}

func TestHoldOf(t *testing.T) {
	if h, ok := HoldOf(&aisend.BlockedError{Err: errors.New("x")}); !ok || h.Code != HoldBlocked || h.Findings == nil {
		t.Fatalf("blocked %+v %v", h, ok)
	}
	if _, ok := HoldOf(errors.New("other")); ok {
		t.Fatal("other errors are not holds")
	}
}

// Answer notes of prepared questions are pseudonymized with the note, sent,
// and quotable as evidence (위험 표: 질문별 한 줄 답 요지).
func TestAnswerNotesAreSentPseudonymizedAndQuotable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.st.DB().Exec(`INSERT INTO scenarios (id, kind, axis_key, text, source, created_at)
		VALUES ('sc1', 'B_past', 'blocked', '최근에 막혔을 때 어떻게 했어요?', 'test', '2026-11-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	m := f.meeting(t, "짧은 기록.")
	if _, err := f.st.DB().Exec(`INSERT INTO meeting_items (meeting_id, scenario_id, position, reason, picked_by) VALUES (?, 'sc1', 1, 'r', 'engine')`, m.ID); err != nil {
		t.Fatal(err)
	}
	answer := "지은이가 이틀 혼자 붙잡았다고 함"
	outcome := "asked"
	if err := f.st.UpdateMeetingItem(ctx, m.ID, "sc1", store.ItemPatch{Outcome: &outcome, AnswerNote: &answer}); err != nil {
		t.Fatal(err)
	}
	f.gen.quotes = func(n string) []map[string]any {
		return []map[string]any{candidate("blocked", "⟦P1⟧이가 이틀 혼자 붙잡았다고 함", map[string]any{"scenario_id": "sc1"})}
	}
	if _, err := f.svc.Extract(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.gen.sent[0], "지은") || !strings.Contains(f.gen.sent[0], "⟦P1⟧이가 이틀") {
		t.Fatal("answer note not sent pseudonymized")
	}
	cands, _ := f.st.ListMeetingCandidates(ctx, m.ID)
	if p := payloadOf(t, cands[0]); p.Quote != answer || !p.QuoteVerified || p.ScenarioID != "sc1" {
		t.Fatalf("payload %+v", p)
	}
	if _, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{}); err != nil {
		t.Fatalf("approve an answer-note quote: %v", err)
	}
}

// 추출 전 기록(빈 raw)·JSON null·필드가 빠진 옛 JSON 모두 목록을 null 이 아니라 []·{} 로 내보낸다(화면이 .length 를 읽음).
func TestDecodeNotesNeverNil(t *testing.T) {
	cases := map[string]json.RawMessage{
		"empty raw":   nil,
		"json null":   json.RawMessage(`null`),
		"old json":    json.RawMessage(`{"callId":"c1","joinedAck":true}`),
		"null fields": json.RawMessage(`{"joined":null,"rejected":null,"unansweredAxes":null}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			n, err := DecodeNotes(raw)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`"joined":[]`, `"rejected":{}`, `"unansweredAxes":[]`} {
				if !strings.Contains(string(b), want) {
					t.Errorf("%s: %s missing %s", name, b, want)
				}
			}
		})
	}
	n, err := DecodeNotes(json.RawMessage(`{"callId":"c1","joined":[{"text":"박지은","token":"P1","display":"지은"}],"joinedAck":true,"rejected":{"quote_not_in_note":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	if n.CallID != "c1" || !n.JoinedAck || len(n.Joined) != 1 || n.Rejected["quote_not_in_note"] != 2 || n.UnansweredAxes == nil {
		t.Errorf("existing values must survive: %+v", n)
	}
}

func TestEncodeNotesEmptyLists(t *testing.T) {
	b := encodeNotes(Notes{ErrorCode: "x"})
	for _, want := range []string{`"joined":[]`, `"rejected":{}`, `"unansweredAxes":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing %s", b, want)
		}
	}
}

// 고쳐서 승인에서 성향을 바꿀 수 있다 — 단, 기존 가설과 이어진 후보는 그 가설의 축을 따른다.
func TestApproveAxisChange(t *testing.T) {
	src := "반나절 넘으면 묻기로 정했다"
	channel := "channel"
	p := Payload{AxisKey: "blocked", Mode: "said", Grade: "G2", Quote: src, QuoteVerified: true, Relation: "new", Polarity: "strength"}
	in, err := ApproveInputFor(store.SourceMeeting, "m", "2026-11-20T00:00:00.000Z", src, p, Approval{Edited: true, AxisKey: &channel})
	if err != nil || in.Evidence.AxisKey != "channel" || !in.Edited {
		t.Fatalf("new candidate axis change: %+v %v", in, err)
	}
	p.Relation, p.HypothesisID = "support", "h1"
	if _, err := ApproveInputFor(store.SourceMeeting, "m", "2026-11-20T00:00:00.000Z", src, p, Approval{Edited: true, AxisKey: &channel}); err == nil {
		t.Fatal("linked candidate moved off its hypothesis' axis")
	}
	same := "blocked"
	if in, err := ApproveInputFor(store.SourceMeeting, "m", "2026-11-20T00:00:00.000Z", src, p, Approval{AxisKey: &same}); err != nil || in.Evidence.AxisKey != "blocked" {
		t.Fatalf("same axis refused: %v", err)
	}
}

// 해명이 붙은 주의할 점 후보: 추출 검증기가 explained 로 표시하고, 승인하면 '사정 있음 — 확인 필요'로 저장돼
// 주의할 점 개수에 들지 않는다.
func TestExplainedCandidateApprovesAsPending(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const explainedNote = "지은이가 막힌 문제를 이틀 동안 혼자 붙잡고 있다가 수요일에야 공유했다. 본인은 다른 사람 시간을 뺏고 싶지 않았다고 말했다."
	m := f.meeting(t, explainedNote)
	f.gen.quotes = func(n string) []map[string]any {
		return []map[string]any{candidate("blocked", n[:strings.Index(n, ".")], map[string]any{"mode": "did", "grade": "G1", "polarity": "caution"})}
	}
	if _, err := f.svc.Extract(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	cands, err := f.st.ListMeetingCandidates(ctx, m.ID)
	if err != nil || len(cands) != 1 {
		t.Fatalf("candidates %v %+v", err, cands)
	}
	if p := payloadOf(t, cands[0]); !p.Explained || !strings.Contains(p.Situation, "다른 사람 시간을 뺏고 싶지 않았다") {
		t.Fatalf("payload %+v", p)
	}
	if _, err := f.svc.Approve(ctx, m.ID, cands[0].ID, Approval{}); err != nil {
		t.Fatal(err)
	}
	v := blockedAxis(t, f)
	if v.CautionCount != 0 || v.ExplainedCount != 1 || len(v.Evidence) != 1 || !v.Evidence[0].ExplanationPendingCheck() {
		t.Fatalf("axis caution %d explained %d evidence %+v", v.CautionCount, v.ExplainedCount, v.Evidence)
	}
}

// 승인 전 확인할 묶음: 확인했으면 없고, 낱말 + 조사("전송이")는 빼고 본다.
func TestJoinsToConfirm(t *testing.T) {
	word, name := Joined{Text: "전송이", Token: "⟦P1⟧", Display: "송이"}, Joined{Text: "박송이", Token: "⟦P1⟧", Display: "송이"}
	if got := (Notes{Joined: []Joined{word, name}}).JoinsToConfirm(); len(got) != 1 || got[0].Text != "박송이" {
		t.Fatalf("got %+v, want only 박송이", got)
	}
	if got := (Notes{Joined: []Joined{word}}).JoinsToConfirm(); len(got) != 0 {
		t.Fatalf("word-only: %+v", got)
	}
	if got := (Notes{Joined: []Joined{name}, JoinedAck: true}).JoinsToConfirm(); len(got) != 0 {
		t.Fatalf("acknowledged: %+v", got)
	}
}
