package feedbackdraft

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// draftGen answers the contract from what it was sent: one item per evidence
// citing it, plus one item naming a ref it was not sent and one without evidence.
type draftGen struct {
	mu    sync.Mutex
	sent  []string
	fail  error
	reply string
}

func (g *draftGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.mu.Lock()
	g.sent = append(g.sent, req.System+"\n"+req.User)
	g.mu.Unlock()
	if g.fail != nil {
		return llm.MessagesResult{}, g.fail
	}
	if g.reply != "" {
		return llm.MessagesResult{Text: g.reply, Model: "fake"}, nil
	}
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	items := []map[string]any{}
	for _, e := range in.Evidence {
		items = append(items, item([]string{e.Ref}, e.AxisLabel+" 이야기 중", "근거대로 "+e.Quote, "일정이 하루 당겨졌다", e.Quote))
	}
	items = append(items, item([]string{"e99"}, "회의에서", "지어낸 행동", nil, "아무 인용"), item(nil, "회의에서", "근거 없는 행동", nil, "아무 인용"))
	b, err := json.Marshal(map[string]any{"items": items})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func (g *draftGen) calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string{}, g.sent...)
}

type fixture struct {
	st     *store.SQLiteStore
	svc    *Service
	gen    *draftGen
	member string
	other  string
	ids    map[string]string // name → evidence id
}

var now = time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)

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
	f := fixture{st: st, gen: &draftGen{}, ids: map[string]string{}}
	f.svc = &Service{Store: st, Sender: aisend.New(f.gen, st, st), Now: func() time.Time { return now }}
	for _, n := range []string{"지은", "민수"} {
		m, err := st.CreateMember(ctx, store.NewMember{DisplayName: n, MeetingCadenceDays: 14, FocusHoursPerDay: 5})
		if err != nil {
			t.Fatal(err)
		}
		if f.member == "" {
			f.member = m.ID
		} else {
			f.other = m.ID
		}
	}
	str := func(s string) *string { return &s }
	add := func(name, member, axis, polarity string, daysAgo int, quote string, situation, behavior *string) {
		e, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: member, AxisKey: axis, SourceKind: "manual",
			ObservedAt: now.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Format(store.TimeLayout), Mode: "did", Grade: "G1",
			Quote: quote, Situation: situation, Behavior: behavior, Polarity: polarity})
		if err != nil {
			t.Fatal(err)
		}
		f.ids[name] = e.ID
	}
	add("strong", f.member, "intake", store.PolarityStrength, 3, "지은이가 질문 7개를 정리해 와서 범위를 먼저 맞췄다", str("범위가 열린 일을 받았을 때"), str("질문 목록을 먼저 만들어 옴"))
	add("old", f.member, "blocked", store.PolarityStrength, 120, "막히자 바로 슬랙에 물었다", nil, nil)
	add("judging", f.member, "feedback", store.PolarityStrength, 10, "리뷰 다음 날 문서를 고쳐 왔다", nil, str("꼼꼼하다"))
	add("caution", f.member, "blocked", store.PolarityCaution, 5, "이틀 동안 막힌 걸 말하지 않았다", str("마감 주"), str("막힌 일을 이틀 동안 공유하지 않음"))
	add("excluded", f.member, "intake", store.PolarityStrength, 2, "잘못 적은 근거", nil, nil)
	add("others", f.other, "intake", store.PolarityStrength, 1, "민수가 일정표를 먼저 공유했다", nil, nil)
	if _, err := st.SetEvidenceExcluded(ctx, f.member, f.ids["excluded"], true, str("잘못 추출")); err != nil {
		t.Fatal(err)
	}
	// 승인 안 된 후보(대기): 초안에 절대 쓰이지 않는다.
	if _, err := st.DB().Exec(`INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at)
		VALUES ('ec', ?, 'meeting', 'm', '{"axis_key":"intake","grade":"G1","quote":"승인 안 한 후보 인용","polarity":"strength"}', 'pending', '2026-11-29T00:00:00.000Z')`, f.member); err != nil {
		t.Fatal(err)
	}
	return f
}

func evidenceIDs(d Draft) []string {
	out := []string{}
	for _, it := range d.Items {
		for _, c := range it.Evidence {
			out = append(out, c.EvidenceID)
		}
	}
	return out
}

// AI 초안: 승인한 그 팀원의 그 쪽(강점) 근거만 보내고(가명), 근거 id 가 틀리거나 없는 항목은 버린다.
// 승인 안 한 후보·제외한 근거·다른 팀원 근거·주의할 점은 보내지도 쓰지도 않는다.
func TestMakeAIKeepsOnlyCitedApprovedEvidence(t *testing.T) {
	f := newFixture(t)
	d, err := f.svc.Make(context.Background(), f.member, Request{Kind: KindStrength, AI: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != SourceAI || d.Fallback != "" || d.EvidenceCount != 3 || d.Dropped != 2 || len(d.Items) != 3 {
		t.Fatalf("draft %+v", d)
	}
	for _, it := range d.Items {
		if len(it.Evidence) == 0 || it.Situation == "" || it.Behavior == "" {
			t.Errorf("item without evidence or sentence: %+v", it)
		}
	}
	// 가장 최근 관찰부터. 인용은 팀장이 쓴 원문(실명 그대로).
	if got := evidenceIDs(d); strings.Join(got, ",") != strings.Join([]string{f.ids["strong"], f.ids["judging"], f.ids["old"]}, ",") {
		t.Errorf("evidence order %v", got)
	}
	if d.Items[0].Evidence[0].Quote != "지은이가 질문 7개를 정리해 와서 범위를 먼저 맞췄다" || !strings.Contains(d.Items[0].Behavior, "지은이가") {
		t.Errorf("not restored to the owner's text: %+v", d.Items[0])
	}
	sent := f.gen.calls()
	if len(sent) != 1 {
		t.Fatalf("%d sends", len(sent))
	}
	for _, leak := range []string{"지은", "민수", "승인 안 한 후보", "잘못 적은 근거", "이틀 동안", f.ids["strong"]} {
		if strings.Contains(sent[0], leak) {
			t.Errorf("sent text carries %q", leak)
		}
	}
	var purpose string
	if err := f.st.DB().QueryRow(`SELECT purpose FROM ai_calls`).Scan(&purpose); err != nil || purpose != string(aisend.PurposeFeedbackDraft) {
		t.Errorf("ai_calls purpose %q %v", purpose, err)
	}
}

// 개선 피드백 = 주의할 점 근거만. 기간·성향으로 좁힌다. 모르는 성향·종류는 거절.
func TestMakePicksByKindAxisAndPeriod(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d, err := f.svc.Make(ctx, f.member, Request{Kind: KindImprove})
	if err != nil || len(d.Items) != 1 || d.Items[0].Evidence[0].EvidenceID != f.ids["caution"] {
		t.Fatalf("improve %+v %v", d, err)
	}
	d, err = f.svc.Make(ctx, f.member, Request{Kind: KindStrength, Days: 30})
	if err != nil || strings.Contains(strings.Join(evidenceIDs(d), ","), f.ids["old"]) || d.EvidenceCount != 2 {
		t.Fatalf("30 days %+v %v", d, err)
	}
	d, err = f.svc.Make(ctx, f.member, Request{Kind: KindStrength, AxisKey: "blocked"})
	if err != nil || d.EvidenceCount != 1 || d.Items[0].Evidence[0].EvidenceID != f.ids["old"] {
		t.Fatalf("axis %+v %v", d, err)
	}
	if _, err := f.svc.Make(ctx, f.member, Request{Kind: KindStrength, AxisKey: "st_energy"}); !errors.Is(err, ErrUnknownAxis) {
		t.Errorf("state axis: %v", err)
	}
	if _, err := f.svc.Make(ctx, f.member, Request{Kind: "praise"}); !errors.Is(err, ErrBadKind) {
		t.Errorf("bad kind: %v", err)
	}
	if _, err := f.svc.Make(ctx, f.member, Request{Kind: KindStrength, Days: -1}); !errors.Is(err, ErrBadPeriod) {
		t.Errorf("bad period: %v", err)
	}
	if len(f.gen.calls()) != 0 {
		t.Error("AI was called without being asked")
	}
}

// 규칙 기반: 상황·행동 칸으로 S·B, 영향은 비움. 행동이 단정 문장이면 인용으로. 맞는 근거가 없으면 보내지 않고 빈 초안.
func TestMakeRulesFromEvidenceFields(t *testing.T) {
	f := newFixture(t)
	d, err := f.svc.Make(context.Background(), f.member, Request{Kind: KindStrength})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != SourceRules || d.Fallback != "" || len(d.Items) != 3 {
		t.Fatalf("draft %+v", d)
	}
	first, judging := d.Items[0], d.Items[1]
	if first.Situation != "범위가 열린 일을 받았을 때" || first.Behavior != "질문 목록을 먼저 만들어 옴" || first.Impact != "" {
		t.Errorf("first %+v", first)
	}
	if judging.Behavior != "리뷰 다음 날 문서를 고쳐 왔다" || judging.Situation != "" {
		t.Errorf("judging behaviour not replaced by the quote: %+v", judging)
	}
	empty, err := f.svc.Make(context.Background(), f.other, Request{Kind: KindImprove, AI: true})
	if err != nil || len(empty.Items) != 0 || empty.EvidenceCount != 0 || len(f.gen.calls()) != 0 {
		t.Fatalf("no evidence: %+v %v (sends %d)", empty, err, len(f.gen.calls()))
	}
}

// AI 가 꺼져 있거나 실패하거나, 쓸 항목이 하나도 없으면 규칙 기반으로(이유를 남김).
func TestMakeFallsBackToRules(t *testing.T) {
	cases := []struct {
		name string
		set  func(f *fixture)
		want string
	}{
		{"no client", func(f *fixture) { f.svc.Sender = aisend.New(nil, f.st, f.st) }, FallbackUnavailable},
		{"model error", func(f *fixture) {
			f.gen.fail = &llm.LLMError{Message: "boom", Err: llm.ErrServerError, Code: "server_error"}
		}, FallbackFailed},
		{"not json", func(f *fixture) { f.gen.reply = "초안입니다" }, FallbackUnusableReply},
		{"only bad items", func(f *fixture) {
			f.gen.reply = `{"items":[{"evidence":["e7"],"situation":"회의에서","behavior":"말했다","impact":null,"quote":"아무 인용"}]}`
		}, FallbackNoValidItems},
		{"held", func(f *fixture) {
			if _, err := f.st.DB().Exec(`UPDATE evidence SET quote = 'Jane Doe 와 범위를 맞췄다' WHERE id = ?`, f.ids["strong"]); err != nil {
				panic(err)
			}
		}, FallbackHeld},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.set(&f)
			d, err := f.svc.Make(context.Background(), f.member, Request{Kind: KindStrength, AI: true})
			if err != nil {
				t.Fatal(err)
			}
			if d.Source != SourceRules || d.Fallback != tc.want || len(d.Items) != 3 {
				t.Fatalf("draft %+v", d)
			}
		})
	}
}

// AI 가 준비 안 됨(예시 모드·CLI 없음·게이트웨이 없음)이면 AI 를 켜고 요청해도 보내지 않는다:
// 생성기를 부르지 않고 ai_calls 에 행(보내기 전 기록·실패 기록)도 남지 않으며, 기본 틀 + ai_unavailable 로 돌아온다.
func TestMakeAINotReadySendsNothing(t *testing.T) {
	f := newFixture(t)
	asked := 0
	f.svc.AIReady = func(context.Context) bool { asked++; return false }
	d, err := f.svc.Make(context.Background(), f.member, Request{Kind: KindStrength, AI: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != SourceRules || d.Fallback != FallbackUnavailable || len(d.Items) != 3 {
		t.Fatalf("draft %+v", d)
	}
	if asked != 1 || len(f.gen.calls()) != 0 {
		t.Fatalf("ready asked %d, generator calls %d", asked, len(f.gen.calls()))
	}
	var rows int
	if err := f.st.DB().QueryRow(`SELECT COUNT(*) FROM ai_calls`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("ai_calls rows %d, want 0", rows)
	}
	// 준비됐으면 그대로 보낸다(켜짐 기본 유지).
	f.svc.AIReady = func(context.Context) bool { return true }
	if d, err = f.svc.Make(context.Background(), f.member, Request{Kind: KindStrength, AI: true}); err != nil || d.Source != SourceAI {
		t.Fatalf("ready draft %+v %v", d, err)
	}
}

// 해명이 붙어 확인을 기다리는 주의할 점은 개선 피드백 재료가 아니다. 팀장이 올리면 재료가 된다.
func TestImproveSkipsExplainedCaution(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	day := now.AddDate(0, 0, -4).Truncate(24 * time.Hour).Format(store.TimeLayout)
	e, err := f.st.AddEvidence(ctx, store.NewEvidence{MemberID: f.member, AxisKey: "intake", SourceKind: "manual", ObservedAt: day,
		Mode: "did", Grade: "G1", Quote: "티켓 3개 중 1개를 끝냈다", Polarity: store.PolarityCaution, Explained: true})
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.svc.Make(ctx, f.member, Request{Kind: KindImprove})
	if err != nil || strings.Contains(strings.Join(evidenceIDs(d), ","), e.ID) {
		t.Fatalf("pending explained caution used: %+v %v", d, err)
	}
	if _, err := f.st.ConfirmExplainedCaution(ctx, f.member, e.ID); err != nil {
		t.Fatal(err)
	}
	d, err = f.svc.Make(ctx, f.member, Request{Kind: KindImprove})
	if err != nil || !strings.Contains(strings.Join(evidenceIDs(d), ","), e.ID) {
		t.Fatalf("confirmed caution missing: %+v %v", d, err)
	}
}
