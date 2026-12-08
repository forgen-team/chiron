package slackpull

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

var now = time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)

func ts(daysAgo int, n int) string {
	return fmt.Sprintf("%d.%06d", now.Add(-time.Duration(daysAgo)*24*time.Hour).Unix(), n)
}

const jieun = "U0JIEUN01"

// in is one collector message by 지은 in channel dev (C0123ABCD).
func in(stamp, text string) Incoming {
	return Incoming{TS: stamp, User: jieun, ChannelID: "C0123ABCD", ChannelName: "dev", Text: text,
		Permalink: "https://acme.slack.com/archives/C0123ABCD/p" + strings.ReplaceAll(stamp, ".", "")}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// noteGen answers the extraction contract: the first message of the note as a
// G1 '행동' candidate (the server must lower it to '말' G2) plus a state candidate.
type noteGen struct {
	mu   sync.Mutex
	sent []string
}

func (g *noteGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.mu.Lock()
	g.sent = append(g.sent, req.System+"\n"+req.User)
	g.mu.Unlock()
	var in struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	first, _, _ := strings.Cut(in.Note, "\n\n")
	b, err := json.Marshal(map[string]any{
		"candidates": []map[string]any{{"axis_key": "blocked", "mode": "did", "grade": "G1", "quote": first, "situation": nil, "behavior": nil,
			"relation": "new", "hypothesis_id": nil, "proposed_statement": nil, "user_interpretation": false, "sensitive": []string{}, "scenario_id": nil}},
		"unanswered_axes":  []string{},
		"state_candidates": []map[string]any{{"axis_key": "st_energy", "quote": first, "quote_kind": "self_report", "stated_level": nil}},
	})
	return llm.MessagesResult{Text: string(b)}, err
}

type fixture struct {
	clock  *time.Time // shared by the service and the store
	st     *store.SQLiteStore
	svc    *Service
	gen    *noteGen
	member store.Member
}

func newFixture(t *testing.T, enabled bool) fixture {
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
	clock := now
	f := fixture{clock: &clock, st: st, gen: &noteGen{}}
	st.SetClock(func() time.Time { return *f.clock })
	f.member = addMember(t, st, "지은", jieun)
	f.svc = &Service{Store: st, Sender: aisend.New(f.gen, st, st), Now: func() time.Time { return *f.clock }}
	if enabled {
		set := store.SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}
		if _, err := st.SetSlackSettings(ctx, set, true); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// at moves the clock of the service and the store.
func (f fixture) at(t time.Time) { *f.clock = t }

// upload is the usual two-message upload of the fixture member.
func (f fixture) upload() Upload {
	return Upload{RunID: "run-1", MemberID: f.member.ID, Messages: []Incoming{
		in(ts(1, 1), "막히면 반나절은 혼자 보고 그다음에 물어볼게요"), in(ts(2, 2), "리뷰는 오전에 몰아서 볼게요")}}
}

func (f fixture) receive(t *testing.T, up Upload) store.SlackPull {
	t.Helper()
	r, err := f.svc.Receive(context.Background(), up)
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	f.svc.Wait()
	p, err := f.st.GetSlackPull(context.Background(), r.PullID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func addMember(t *testing.T, st *store.SQLiteStore, name, slack string) store.Member {
	t.Helper()
	ctx := context.Background()
	m, err := st.CreateMember(ctx, store.NewMember{DisplayName: name, MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	if m, err = st.UpdateMember(ctx, m.ID, store.MemberPatch{SlackName: &slack}); err != nil {
		t.Fatal(err)
	}
	return m
}

func count(t *testing.T, st *store.SQLiteStore, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 꺼져 있으면(기본값) 대상이 비고, 올려도 받지 않는다. 켜려면 안내 확인이 필요하다.
func TestDisabledDoesNotCollect(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	set, err := f.st.SlackSettings(ctx)
	if err != nil || set.Enabled {
		t.Fatalf("default settings %+v %v, want off", set, err)
	}
	if ts, err := f.svc.Targets(ctx, ""); err != nil || len(ts) != 0 {
		t.Fatalf("targets while off: %v %v", ts, err)
	}
	if _, err := f.svc.Receive(ctx, f.upload()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("receive while off: %v", err)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM slack_pulls`) != 0 {
		t.Fatal("a switched-off upload was stored")
	}
	if _, err := f.st.SetSlackSettings(ctx, store.SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}, false); err == nil {
		t.Fatal("switched on without confirming the notice")
	}
}

// 대상: 슬랙 이름이 있는 팀원만, id·슬랙 이름·시작일만(이름·기록 없음), 주기 안에 받은 팀원은 빠진다.
func TestTargetsOnlyWhoAndSince(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	addMember(t, f.st, "민수", "")
	old := addMember(t, f.st, "하늘", "U0HANUL01")
	// 012 이전에 적은 표시 이름(ID 아님)은 대상에서 빠진다(보안 검토 M1) — 화면이 ID 를 달라고 한다.
	if _, err := f.st.DB().Exec(`UPDATE members SET slack_name = '하늘 님' WHERE id = ?`, old.ID); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Targets(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{{MemberID: f.member.ID, SlackUser: jieun, Since: now.Local().AddDate(0, 0, -7).Format("2006-01-02")}}
	if jsonOf(t, got) != jsonOf(t, want) {
		t.Fatalf("targets %s, want %s", jsonOf(t, got), jsonOf(t, want))
	}
	if strings.Contains(jsonOf(t, got), "지은") {
		t.Fatal("a target carries the member's name")
	}
	f.receive(t, f.upload())
	if got, _ := f.svc.Targets(ctx, ""); len(got) != 0 {
		t.Fatalf("collected within the interval but still a target: %v", got)
	}
	f.at(now.Add(25 * time.Hour))
	if got, _ := f.svc.Targets(ctx, ""); len(got) != 1 {
		t.Fatalf("not a target after the interval: %v", got)
	}
}

// 후보는 source_kind='slack', '말' G2 이하, 상태 후보 없음, 후보 뽑기는 가명 처리 경로(aisend). 다시 올리면 같은 메시지는 건너뛴다.
func TestReceiveQueuesSaidCandidatesAndSkipsDuplicates(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	p := f.receive(t, f.upload())
	if p.Trigger != store.TriggerCollector || p.RunID != "run-1" || p.Fetched != 2 || p.New != 2 || p.Skipped != 0 || p.Candidates != 1 ||
		p.ErrorCode != nil || deref(p.ExtractionState) != store.ExtractionDone || !p.Called {
		t.Fatalf("first pull %+v", p)
	}
	cands, err := f.st.ListSourceCandidates(ctx, store.SourceSlack, p.ID)
	if err != nil || len(cands) != 1 {
		t.Fatalf("candidates %v %v", cands, err)
	}
	payload, _ := meetings.DecodePayload(cands[0])
	if cands[0].SourceKind != "slack" || payload.Mode != "said" || payload.Grade != "G2" || !payload.QuoteVerified {
		t.Fatalf("candidate %+v payload %+v", cands[0], payload)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM state_candidates`) != 0 {
		t.Fatal("a state candidate was made from Slack messages")
	}
	if count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE source_kind = 'slack'`) != 1 {
		t.Fatal("the extraction did not go through aisend (no send log)")
	}
	if sent := f.gen.sent[0]; !strings.Contains(sent, "G1\" 을 쓰지 않는다") || strings.Contains(sent, "acme.slack.com") || strings.Contains(sent, "\"dev\"") {
		t.Fatalf("extraction prompt lacks the said-only note or carries channel/link:\n%s", sent)
	}
	up := f.upload()
	up.RunID = "run-2"
	// 주기 안에 다시 올리면 받지 않는다(보안 검토 L2), 주기가 지나면 받고 같은 메시지는 건너뛴다.
	f.at(now.Add(time.Hour))
	if _, err := f.svc.Receive(ctx, up); !errors.Is(err, ErrNotDue) {
		t.Fatalf("upload within the interval: %v", err)
	}
	f.at(now.Add(25 * time.Hour))
	p2 := f.receive(t, up)
	if p2.Fetched != 2 || p2.New != 0 || p2.Skipped != 2 || p2.Called || len(f.gen.sent) != 1 {
		t.Fatalf("second pull %+v, extraction calls %d", p2, len(f.gen.sent))
	}
}

// 승인한 것만 근거: '행동'·G1 으로 고쳐 승인할 수 없고, 근거 날짜는 메시지를 쓴 날.
func TestApproveKeepsSaidAndMessageDay(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	pull := f.receive(t, f.upload()).ID
	cands, _ := f.st.ListSourceCandidates(ctx, store.SourceSlack, pull)
	g1, did := extract.GradeG1, extract.ModeDid
	if _, err := f.svc.Approve(ctx, pull, cands[0].ID, meetings.Approval{Grade: &g1}); !errors.Is(err, ErrSaidOnly) {
		t.Fatalf("G1 approval: %v", err)
	}
	if _, err := f.svc.Approve(ctx, pull, cands[0].ID, meetings.Approval{Mode: &did}); !errors.Is(err, ErrSaidOnly) {
		t.Fatalf("did approval: %v", err)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM evidence`) != 0 {
		t.Fatal("evidence before approval")
	}
	if _, err := f.svc.Approve(ctx, pull, cands[0].ID, meetings.Approval{}); err != nil {
		t.Fatal(err)
	}
	var kind, mode, grade, observed string
	if err := f.st.DB().QueryRow(`SELECT source_kind, mode, grade, observed_at FROM evidence`).Scan(&kind, &mode, &grade, &observed); err != nil {
		t.Fatal(err)
	}
	if kind != "slack" || mode != "said" || grade != "G2" || observed[:10] != now.AddDate(0, 0, -2).Format("2006-01-02") {
		t.Fatalf("evidence %s %s %s %s", kind, mode, grade, observed)
	}
	msgs, _ := f.st.SlackPullMessages(ctx, pull)
	if o := OriginOf(msgs, "혼자 보고"); o == nil || o.Channel != "dev" || !strings.HasPrefix(o.Permalink, "https://acme.slack.com/") || msgs[0].ChannelID != "C0123ABCD" {
		t.Fatalf("origin %+v msgs %+v", o, msgs)
	}
}

// 하루 상한(후보 뽑기 호출): 닿으면 메시지는 남기고 뽑기는 하지 않는다('다시 뽑기'로 나중에).
func TestDailyCap(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	other := addMember(t, f.st, "민수", "U0MINSU01")
	if _, err := f.st.SetSlackSettings(ctx, store.SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 1}, false); err != nil {
		t.Fatal(err)
	}
	f.receive(t, f.upload())
	minsu := in(ts(1, 7), "배포는 내일 오전에 할게요")
	minsu.User = "U0MINSU01"
	second := f.receive(t, Upload{MemberID: other.ID, Messages: []Incoming{minsu}})
	if len(f.gen.sent) != 1 || deref(second.ErrorCode) != CodeDailyCap || second.Called || second.New != 1 {
		t.Fatalf("cap: calls %d, second pull %+v", len(f.gen.sent), second)
	}
}

// 서버도 DM·그룹 DM 을 다시 거른다(수집기가 걸렀어도): D… 채널 ID·D… 링크·mpdm- 이름. 계약 밖 항목은 이유별로 센다.
func TestCheckMessagesContract(t *testing.T) {
	dmID := in(ts(1, 3), "DM")
	dmID.ChannelID, dmID.Permalink = "D0123ABCD", "https://acme.slack.com/archives/C0123ABCD/p3"
	dmLink := in(ts(1, 4), "DM 링크")
	dmLink.Permalink = "https://acme.slack.com/archives/D0123ABCD/p1"
	mpdm := in(ts(1, 5), "그룹 DM")
	mpdm.ChannelID, mpdm.ChannelName = "G0123ABCD", "mpdm-a--b-1"
	httpLink := in(ts(1, 6), "http 링크")
	httpLink.Permalink = "http://acme.slack.com/archives/C0123ABCD/p1"
	im := in(ts(1, 11), "is_im 표시")
	im.ChannelID, im.IsIM = "C0IMFLAG1", true
	mpim := in(ts(1, 12), "is_mpim 표시")
	mpim.ChannelID, mpim.ChannelName, mpim.IsMPIM = "G0MPFLAG1", "지은-민수", true
	other := in(ts(1, 13), "다른 사람 글")
	other.User = "U0OTHER01"
	noUser := in(ts(1, 14), "작성자 없음")
	noUser.User = ""
	noID := in(ts(1, 8), "채널 ID 없음")
	noID.ChannelID = ""
	named := in(ts(1, 9), "  남김 2  ")
	named.ChannelName = "#general"
	got := CheckMessages([]Incoming{in(ts(1, 1), "남김"), in(ts(1, 1), "같은 ts"), dmID, dmLink, mpdm, httpLink,
		in(ts(20, 5), "기간 밖"), in("123", "ts 틀림"), noID, named, in(ts(1, 10), " "), im, mpim, other, noUser}, jieun, now, 7)
	if len(got.Messages) != 2 || *got.Messages[1].Text != "남김 2" || got.Messages[1].Channel != "general" {
		t.Fatalf("kept %+v", got.Messages)
	}
	want := map[string]int{"duplicate": 1, "dm": 5, "other_user": 2, "bad_permalink": 1, "outside_period": 1, "bad_ts": 1, "bad_channel": 1, "bad_text": 1}
	if jsonOf(t, got.Dropped) != jsonOf(t, want) {
		t.Fatalf("dropped %v, want %v", got.Dropped, want)
	}
	if none := CheckMessages([]Incoming{in(ts(1, 1), "남김")}, "", now, 7); len(none.Messages) != 0 {
		t.Fatal("kept a message without knowing the member's user id")
	}
}

// 수집기가 읽지 못한 팀원은 오류 코드만 남고(모르는 코드는 collector_error), 대상이 아닌 팀원은 받지 않는다.
func TestCollectorErrorAndNotTarget(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	for i, code := range []string{"slack_auth", "made-up-code"} {
		want := map[string]string{"slack_auth": "slack_auth", "made-up-code": "collector_error"}[code]
		f.at(now.Add(time.Duration(i) * 25 * time.Hour))
		p := f.receive(t, Upload{MemberID: f.member.ID, Error: code})
		if deref(p.ErrorCode) != want || p.Called || p.Fetched != 0 {
			t.Fatalf("%s: pull %+v", code, p)
		}
	}
	if count(t, f.st, `SELECT COUNT(*) FROM slack_messages`) != 0 || len(f.gen.sent) != 0 {
		t.Fatal("an error upload stored messages or called the model")
	}
	noSlack := addMember(t, f.st, "민수", "")
	named := addMember(t, f.st, "하늘", "U0HANUL01")
	if _, err := f.st.DB().Exec(`UPDATE members SET slack_name = '하늘' WHERE id = ?`, named.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{noSlack.ID, named.ID, "nobody"} {
		if _, err := f.svc.Receive(ctx, Upload{MemberID: id, Messages: f.upload().Messages}); !errors.Is(err, ErrNotTarget) {
			t.Fatalf("%s: %v, want ErrNotTarget", id, err)
		}
	}
}

// 팀원 삭제 시 가져온 원문·가져오기 기록·후보·전송 기록이 남지 않는다.
func TestMemberDeleteRemovesSlackData(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	f.receive(t, f.upload())
	if count(t, f.st, `SELECT COUNT(*) FROM slack_messages`) != 2 || count(t, f.st, `SELECT COUNT(*) FROM ai_calls`) != 1 {
		t.Fatal("seed did not collect")
	}
	if err := f.st.DeleteMember(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"slack_messages", "slack_pulls", "evidence_candidates", "ai_calls"} {
		if n := count(t, f.st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
}

func TestValidUserID(t *testing.T) {
	for _, ok := range []string{"U0123ABCD", "W0123ABCD", " U0JIEUN01 "} {
		if !ValidUserID(ok) {
			t.Errorf("%q rejected", ok)
		}
	}
	for _, bad := range []string{"", "김지은", "@jieun", "홍 길동", "u0123abcd", "C0123ABCD", "D0123ABCD", "U01", "U0123ABCD> after:2020-01-01", "<@U0123ABCD>"} {
		if ValidUserID(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// 하루 상한은 세기와 기록이 한 트랜잭션: 상한 1이면 두 번째 예약은 실패하고 daily_cap 이 남는다.
func TestReserveSlackExtraction(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	other := addMember(t, f.st, "민수", "U0MINSU01")
	var pulls []string
	for _, m := range []string{f.member.ID, other.ID} {
		id, err := f.st.StartCollectorPull(ctx, store.NewSlackPull{RunID: "r", MemberID: m, Trigger: store.TriggerCollector, Days: 7}, 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		pulls = append(pulls, id)
	}
	if _, err := f.st.StartCollectorPull(ctx, store.NewSlackPull{RunID: "r", MemberID: other.ID, Trigger: store.TriggerCollector, Days: 7}, 24*time.Hour); !errors.Is(err, store.ErrSlackNotDue) {
		t.Fatalf("second pull within the interval: %v", err)
	}
	day := startOfDay(now)
	if ok, err := f.st.ReserveSlackExtraction(ctx, pulls[0], day, 1); !ok || err != nil {
		t.Fatalf("first reserve %v %v", ok, err)
	}
	if ok, err := f.st.ReserveSlackExtraction(ctx, pulls[1], day, 1); ok || err != nil {
		t.Fatalf("second reserve %v %v", ok, err)
	}
	p, _ := f.st.GetSlackPull(ctx, pulls[1])
	if p.Called || deref(p.ErrorCode) != CodeDailyCap {
		t.Fatalf("capped pull %+v", p)
	}
}

// 조각 업로드(witems nginx 1m): 같은 runId·pullId 로 이어 받고, 후보 뽑기는 마지막 조각 뒤 한 번만.
// 이어 받기는 주기 검사 대상이 아니고, 다른 팀원·다른 run·닫힌 pull 에는 붙지 않는다.
func TestReceiveInParts(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	up := f.upload()
	first := up
	first.Messages, first.More = up.Messages[:1], true
	r1, err := f.svc.Receive(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	if len(f.gen.sent) != 0 {
		t.Fatal("extracted before the last part")
	}
	other := addMember(t, f.st, "민수", "U0MINSU01")
	for name, bad := range map[string]Upload{
		"other member": {RunID: "run-1", MemberID: other.ID, PullID: r1.PullID, Messages: []Incoming{}},
		"other run":    {RunID: "run-x", MemberID: f.member.ID, PullID: r1.PullID, Messages: []Incoming{}},
		"unknown pull": {RunID: "run-1", MemberID: f.member.ID, PullID: "nope", Messages: []Incoming{}},
	} {
		if _, err := f.svc.Receive(ctx, bad); !errors.Is(err, ErrBadPart) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	last := up
	last.PullID, last.Messages = r1.PullID, up.Messages[1:]
	r2, err := f.svc.Receive(ctx, last)
	if err != nil || r2.PullID != r1.PullID {
		t.Fatalf("last part %+v %v", r2, err)
	}
	f.svc.Wait()
	p, _ := f.st.GetSlackPull(ctx, r1.PullID)
	if p.Fetched != 2 || p.New != 2 || !p.Called || p.FinishedAt == nil || len(f.gen.sent) != 1 || count(t, f.st, `SELECT COUNT(*) FROM slack_pulls`) != 1 {
		t.Fatalf("pull %+v, extractions %d", p, len(f.gen.sent))
	}
	if _, err := f.svc.Receive(ctx, last); !errors.Is(err, ErrBadPart) {
		t.Fatalf("a part after the last: %v", err)
	}
	// 조각을 올리다 413 이면 수집기가 그 pull 에 오류를 남기고 닫는다(뽑기 없음).
	f.at(now.Add(25 * time.Hour))
	open := up
	open.RunID, open.Messages, open.More = "run-2", []Incoming{in(ts(0, 30), "이어서 올릴 글")}, true
	r3, err := f.svc.Receive(ctx, open)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Receive(ctx, Upload{RunID: "run-2", MemberID: f.member.ID, PullID: r3.PullID, Messages: []Incoming{}, Error: "payload_too_large"}); err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	p3, _ := f.st.GetSlackPull(ctx, r3.PullID)
	if deref(p3.ErrorCode) != "payload_too_large" || p3.Called || p3.FinishedAt == nil || len(f.gen.sent) != 1 {
		t.Fatalf("closed by error %+v", p3)
	}
}
