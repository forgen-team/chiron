package judgecheck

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
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// judgeGen answers the contract from what it was sent: the newest message as
// contradicting, the next as supporting, the first evidence quote as
// supporting, and one made-up quote the server must drop.
type judgeGen struct {
	mu   sync.Mutex
	sent []string
	fail error
}

func (g *judgeGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.mu.Lock()
	g.sent = append(g.sent, req.System+"\n"+req.User)
	g.mu.Unlock()
	if g.fail != nil {
		return llm.MessagesResult{}, g.fail
	}
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	fs := []map[string]any{
		finding("j1", "supports", "slack", "m1", "회의에서 한마디도 안 했다", nil),
		finding("j1", "contradicts", "slack", in.Messages[0].Ref, in.Messages[0].Text, "마감 중에도 먼저 알리겠다고 씀"),
		finding("j1", "supports", "evidence", in.Evidence[0].Ref, in.Evidence[0].Quote, nil),
	}
	if len(in.Messages) > 1 {
		fs = append(fs, finding("j1", "supports", "slack", in.Messages[1].Ref, in.Messages[1].Text, nil))
	}
	b, err := json.Marshal(map[string]any{"findings": fs})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func (g *judgeGen) calls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.sent)
}

type fixture struct {
	st     *store.SQLiteStore
	svc    *Service
	gen    *judgeGen
	member store.Member
	judge  store.Hypothesis
	pullID string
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
	f := fixture{st: st, gen: &judgeGen{}}
	f.svc = &Service{Store: st, Sender: aisend.New(f.gen, st, st)}
	if f.member, err = st.CreateMember(ctx, store.NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5}); err != nil {
		t.Fatal(err)
	}
	if f.judge, err = st.AddJudgment(ctx, f.member.ID, "stress_signs", store.NewHypothesis{Statement: "지은은 압박이 있으면 말이 줄어든다"}); err != nil {
		t.Fatal(err)
	}
	return f
}

// addSources puts one approved evidence on the judgment's axis and two Slack messages.
func (f *fixture) addSources(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.st.AddEvidence(ctx, store.NewEvidence{MemberID: f.member.ID, AxisKey: "stress_signs", SourceKind: "manual",
		ObservedAt: time.Now().UTC().AddDate(0, 0, -3).Truncate(24 * time.Hour).Format(store.TimeLayout), Mode: "said", Grade: "G2",
		Quote: "마감 주에는 회의에서 거의 말을 안 했다고 함"}); err != nil {
		t.Fatal(err)
	}
	pull, err := f.st.StartSlackPull(ctx, store.NewSlackPull{RunID: "run", MemberID: f.member.ID, Trigger: "manual", Days: 7})
	if err != nil {
		t.Fatal(err)
	}
	f.pullID = pull
	posted := func(h int) string {
		return time.Now().UTC().Add(-time.Duration(h) * time.Hour).Format(store.TimeLayout)
	}
	text := func(s string) *string { return &s }
	if _, err := f.st.SaveSlackMessages(ctx, pull, f.member.ID, []store.SlackMessage{
		{Channel: "dev", TS: "1.1", Permalink: "https://acme.slack.com/archives/C1/p11", Text: text("마감이라 바쁘지만 진행 상황은 먼저 공유할게요"), PostedAt: posted(2)},
		{Channel: "dev", TS: "1.2", Permalink: "https://acme.slack.com/archives/C1/p12", Text: text("오늘은 회의 말고 코드에만 집중할게요"), PostedAt: posted(30)},
	}); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, st *store.SQLiteStore, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 판단만 있고 비교할 근거·메시지가 없으면 보내지 않고 '근거 없음'으로 남긴다.
func TestRunWithoutSourcesSendsNothing(t *testing.T) {
	f := newFixture(t)
	v, err := f.svc.Run(context.Background(), f.member.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.gen.calls() != 0 || count(t, f.st, `SELECT COUNT(*) FROM ai_calls`) != 0 {
		t.Fatal("a check with nothing to compare called the model")
	}
	if !v.Notes.NoSources || len(v.Results) != 1 || v.Results[0].Outcome != OutcomeNoBasis || v.Results[0].Judgment.Confidence != "unknown" {
		t.Fatalf("view %+v", v)
	}
}

// 점검: 지어낸 인용은 버리고(이유 남김), 어긋남이 먼저, 보낸 글에 실명 없음, 실행 시각·대상·범위가 남는다.
func TestRunChecksAndOrdersContradictionsFirst(t *testing.T) {
	f := newFixture(t)
	f.addSources(t)
	v, err := f.svc.Run(context.Background(), f.member.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Results) != 1 || v.Results[0].Outcome != OutcomeContradicted {
		t.Fatalf("results %+v", v.Results)
	}
	fs := v.Results[0].Findings
	if len(fs) != 3 || fs[0].Verdict != VerdictContradicts || fs[0].Quote != "마감이라 바쁘지만 진행 상황은 먼저 공유할게요" {
		t.Fatalf("findings %+v", fs)
	}
	if v.Notes.Rejected[string(ReasonQuoteNotInSource)] != 1 {
		t.Errorf("made-up quote not recorded as dropped: %+v", v.Notes)
	}
	if len(v.Scope.EvidenceIDs) != 1 || len(v.Scope.SlackMessageIDs) != 2 || v.Scope.SlackDays != store.JudgeSlackDays || v.CreatedAt == "" {
		t.Errorf("scope %+v at %q", v.Scope, v.CreatedAt)
	}
	var sent string
	if err := f.st.DB().QueryRow(`SELECT sent_text FROM ai_calls WHERE purpose = 'judge_check'`).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent, "지은") || !strings.Contains(sent, ContractVersion) {
		t.Errorf("sent text leaks the name or misses the contract: %s", sent)
	}
	// 판단 점검은 근거를 만들지 않는다: 확신도는 여전히 '모름'.
	if v.Results[0].Judgment.Confidence != "unknown" {
		t.Errorf("a check moved the confidence: %+v", v.Results[0].Judgment)
	}
}

// 슬랙 인용 → 근거 후보(말 G2, 판단에 연결) → 승인하면 근거가 되고 규칙대로 확신도가 바뀐다.
func TestSlackQuoteBecomesCandidateThenEvidence(t *testing.T) {
	f := newFixture(t)
	f.addSources(t)
	ctx := context.Background()
	v, err := f.svc.Run(ctx, f.member.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	var slackF, evF store.JudgeFinding
	for _, x := range v.Results[0].Findings {
		if x.SourceKind == SourceSlack && x.Verdict == VerdictContradicts {
			slackF = x
		}
		if x.SourceKind == SourceEvidence {
			evF = x
		}
	}
	if _, err := f.svc.AddCandidate(ctx, f.member.ID, v.ID, evF.ID); !errors.Is(err, ErrNotSlackFinding) {
		t.Fatalf("evidence quote queued again: %v", err)
	}
	c, err := f.svc.AddCandidate(ctx, f.member.ID, v.ID, slackF.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := meetings.DecodePayload(c)
	if err != nil {
		t.Fatal(err)
	}
	if c.SourceKind != store.SourceSlack || c.SourceID != f.pullID || c.State != store.CandidatePending ||
		p.Grade != "G2" || p.Mode != "said" || p.Relation != "contradict" || p.HypothesisID != f.judge.ID || p.FromCheck != slackF.ID ||
		p.Polarity != store.PolarityCaution { // 강점 판단에 어긋나는 글 → 주의할 점 쪽(승인 때 고칠 수 있음)
		t.Fatalf("candidate %+v payload %+v", c, p)
	}
	if _, err := f.svc.AddCandidate(ctx, f.member.ID, v.ID, slackF.ID); !errors.Is(err, store.ErrFindingTaken) {
		t.Fatalf("queued twice: %v", err)
	}
	// '다시 뽑기'가 판단 점검에서 넣은 후보를 지우지 않는다.
	if err := f.st.ReplaceSourceCandidates(ctx, f.member.ID, store.SourceSlack, f.pullID, nil); err != nil {
		t.Fatal(err)
	}
	slack := &slackpull.Service{Store: f.st}
	g1 := "G1"
	if _, err := slack.Approve(ctx, f.pullID, c.ID, meetings.Approval{Edited: true, Grade: &g1}); !errors.Is(err, slackpull.ErrSaidOnly) {
		t.Fatalf("G1 approval: %v", err)
	}
	if _, err := slack.Approve(ctx, f.pullID, c.ID, meetings.Approval{}); err != nil {
		t.Fatal(err)
	}
	axes, err := f.st.MemberProfile(ctx, f.member.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range axes {
		for _, h := range a.Hypotheses {
			if h.ID == f.judge.ID && (h.Confidence != "conflict" || h.ContraCount != 1 || h.Origin != store.OriginJudgment) {
				t.Errorf("judgment after one approved contradicting quote: %+v", h)
			}
		}
	}
	after, err := f.svc.Get(ctx, f.member.ID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := after.Results[0].Findings[0]; got.CandidateID == nil || got.CandidateState == nil || *got.CandidateState != store.CandidateApproved {
		t.Errorf("finding does not show the approved candidate: %+v", got)
	}
}

// 보류(사전에 없는 이름)면 보내지 않고 저장하지 않는다. 모델 실패는 실패로 남는다.
func TestHoldSendsNothingAndFailureIsRecorded(t *testing.T) {
	f := newFixture(t)
	f.addSources(t)
	ctx := context.Background()
	if _, err := f.st.AddJudgment(ctx, f.member.ID, "blocked", store.NewHypothesis{Statement: "민수 선배가 있으면 묻지 않는다"}); err != nil {
		t.Fatal(err)
	}
	var hold *aisend.HoldError
	if _, err := f.svc.Run(ctx, f.member.ID, nil); !errors.As(err, &hold) {
		t.Fatalf("want a hold, got %v", err)
	}
	if f.gen.calls() != 0 || count(t, f.st, `SELECT COUNT(*) FROM judgment_checks`) != 0 {
		t.Fatal("held check was sent or stored")
	}
	f.gen.fail = &llm.LLMError{Message: "down", Err: llm.ErrServerError, Code: "server_error"}
	if _, err := f.svc.Run(ctx, f.member.ID, []string{f.judge.ID}); err == nil {
		t.Fatal("model failure not returned")
	}
	if count(t, f.st, `SELECT COUNT(*) FROM judgment_checks WHERE state = 'failed'`) != 1 {
		t.Fatal("failed check not recorded")
	}
}

// 팀원을 지우면 판단 점검 결과도 0.
func TestDeleteMemberLeavesNoCheck(t *testing.T) {
	f := newFixture(t)
	f.addSources(t)
	ctx := context.Background()
	if _, err := f.svc.Run(ctx, f.member.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.st.DeleteMember(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"judgment_checks", "judgment_findings", "hypotheses", "evidence_candidates"} {
		if n := count(t, f.st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s keeps %d rows after delete", table, n)
		}
	}
}

// 판단이 없으면 점검하지 않는다.
func TestRunNeedsAJudgment(t *testing.T) {
	f := newFixture(t)
	if _, err := f.st.SetHypothesisRetired(context.Background(), f.member.ID, f.judge.ID, true, ptr("맞지 않음")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Run(context.Background(), f.member.ID, nil); !errors.Is(err, ErrNoJudgments) {
		t.Fatalf("got %v", err)
	}
}

func ptr(s string) *string { return &s }
