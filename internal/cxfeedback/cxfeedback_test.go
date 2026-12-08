package cxfeedback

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
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)

func input() Input {
	return Input{
		Features: []Feature{{Ref: "f1", Title: "예약 화면", ReleasedOn: "2026-11-01", PRs: []string{"예약 화면 새로 고침"}},
			{Ref: "f2", Title: "문자 발송", ReleasedOn: "2026-11-20", PRs: []string{}}},
		Feedback: []Feedback{{Ref: "q1", PostedOn: "2026-11-10", Text: "예약이 빨라졌어요"}, {Ref: "q2", PostedOn: "2026-11-10", Text: "문자 설정 어디?"},
			{Ref: "q3", PostedOn: "2026-11-22", Text: "점심 뭐 먹지"}, {Ref: "q4", PostedOn: "2026-11-22", Text: "예약 저장 오류"}},
	}
}

func link(fb string, feature any, kind string, conf any, reason any) map[string]any {
	return map[string]any{"feedback": fb, "feature": feature, "kind": kind, "confidence": conf, "reason": reason}
}

// AI 계약(chiron.cxlink.v1): ref·종류·확신도(0~1) 검사, 출시 전 글에 기능 연결 금지, 사람 평가 까닭은 지움.
func TestParseContract(t *testing.T) {
	reply, _ := json.Marshal(map[string]any{"links": []any{
		link("q1", "f1", "praise", 0.9, "예약이 빨라졌다는 말"),
		link("q2", "f2", "question", 0.6, nil),                                         // f2 는 글보다 뒤에 출시 → 기능만 지움
		link("q3", "f1", "none", 0.8, "개발자가 잘못 만들었다"),                                  // none 은 기능 없음, 사람 평가 까닭은 지움
		link("q4", "f9", "bug", 0.7, strings.Repeat("가", MaxReasonRunes+1)),            // 없는 기능·긴 까닭 지움
		link("q1", "f1", "praise", 0.9, nil),                                           // 중복
		link("q9", nil, "bug", 0.5, nil),                                               // 없는 글
		link("q2", nil, "angry", 0.5, nil),                                             // 없는 종류
		link("q2", nil, "bug", 1.5, nil),                                               // 범위 밖 확신도
		link("q2", nil, "bug", "높음", nil),                                              // 숫자 아님
		map[string]any{"feedback": "q2", "kind": "bug", "confidence": 0.5, "score": 3}, // 다른 필드
	}})
	res, err := Parse("```json\n"+string(reply)+"\n```", input())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Links) != 4 || len(res.Rejected) != 6 {
		t.Fatalf("links %+v rejected %+v", res.Links, res.Rejected)
	}
	got := map[string]Link{}
	for _, l := range res.Links {
		got[l.Feedback] = l
	}
	if l := got["q1"]; l.Feature == nil || *l.Feature != "f1" || l.Confidence != 0.9 || l.Reason == nil {
		t.Errorf("q1 %+v", l)
	}
	if l := got["q2"]; l.Feature != nil || l.Adjusted[0] != ReasonFeatureTooLate {
		t.Errorf("q2 %+v", l)
	}
	if l := got["q3"]; l.Feature != nil || l.Reason != nil || strings.Join(l.Adjusted, ",") != ReasonNotFeedback+","+ReasonPersonJudgment {
		t.Errorf("q3 %+v", l)
	}
	if l := got["q4"]; l.Feature != nil || l.Reason != nil || strings.Join(l.Adjusted, ",") != ReasonUnknownFeature+","+ReasonReasonTooLong {
		t.Errorf("q4 %+v", l)
	}
	reasons := []string{}
	for _, r := range res.Rejected {
		reasons = append(reasons, r.Reason)
	}
	if strings.Join(reasons, ",") != "duplicate,unknown_feedback,bad_kind,bad_confidence,bad_confidence,bad_shape" {
		t.Errorf("rejections %v", reasons)
	}
	for _, bad := range []string{"말로 답함", `{"items":[]}`, `{"links":[],"extra":1}`} {
		if _, err := Parse(bad, input()); !errors.Is(err, ErrNotJSON) && !errors.Is(err, ErrContract) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// linkGen answers the contract from what it was sent: each message to the first feature as praise.
type linkGen struct {
	mu   sync.Mutex
	sent []string
}

func (g *linkGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.mu.Lock()
	g.sent = append(g.sent, req.System+"\n"+req.User)
	g.mu.Unlock()
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	links := []any{}
	for _, fb := range in.Feedback {
		links = append(links, link(fb.Ref, in.Features[0].Ref, "praise", 0.8, "예약 화면을 말함"))
	}
	b, err := json.Marshal(map[string]any{"links": links})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

type fixture struct {
	st  *store.SQLiteStore
	svc *Service
	gen *linkGen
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
	st.SetClock(func() time.Time { return now })
	if _, err := st.SetCXSettings(ctx, store.CXSettings{Enabled: true, Channels: []string{"C0CXDESK1"}, Repos: []string{"acme/app"}, Days: 30}, true); err != nil {
		t.Fatal(err)
	}
	gen := &linkGen{}
	return fixture{st: st, gen: gen, svc: &Service{Store: st, Sender: aisend.New(gen, st, st), Now: func() time.Time { return now }}}
}

func ts(hoursAgo, n int) string {
	return fmt.Sprintf("%d.%06d", now.Add(-time.Duration(hoursAgo)*time.Hour).Unix(), n)
}

func msg(hoursAgo, n int, text string) IncomingMessage {
	s := ts(hoursAgo, n)
	return IncomingMessage{TS: s, Text: text, Permalink: "https://acme.slack.com/archives/C0CXDESK1/p" + strings.ReplaceAll(s, ".", "")}
}

// 수집기 업로드: 지정한 채널·저장소만, 꺼져 있으면 거절, 기간·모양·링크가 맞지 않으면 버림, 중복은 건너뜀.
func TestReceive(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.ReceiveFeedback(ctx, FeedbackUpload{ChannelID: "C0OTHER01", Messages: []IncomingMessage{msg(1, 1, "x")}}); !errors.Is(err, ErrNotDesignated) {
		t.Fatalf("other channel: %v", err)
	}
	wrongLink := msg(2, 2, "다른 채널 링크")
	wrongLink.Permalink = "https://acme.slack.com/archives/C0OTHER01/p1"
	up := FeedbackUpload{ChannelID: "C0CXDESK1", Messages: []IncomingMessage{msg(1, 1, "예약이 빨라졌어요"), wrongLink, msg(24*40, 3, "기간 밖"),
		{TS: "abc", Text: "모양", Permalink: "https://acme.slack.com/archives/C0CXDESK1/pabc"}, msg(3, 4, "  ")}}
	rec, err := f.svc.ReceiveFeedback(ctx, up)
	if err != nil || rec.New != 1 || rec.Dropped != 4 {
		t.Fatalf("receipt %+v %v", rec, err)
	}
	if rec, _ := f.svc.ReceiveFeedback(ctx, FeedbackUpload{ChannelID: "C0CXDESK1", Messages: []IncomingMessage{msg(1, 1, "예약이 빨라졌어요")}}); rec.Skipped != 1 {
		t.Fatalf("duplicate %+v", rec)
	}
	merged := now.Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	prs := PRUpload{Repo: "Acme/App", PRs: []IncomingPR{
		{Number: 12, Title: "예약 화면", URL: "https://github.com/acme/app/pull/12", MergedAt: merged, Author: "Jieun-Dev", Coauthors: []string{"minsu", "bot[bot]"}},
		{Number: 13, Title: "다른 저장소 링크", URL: "https://github.com/evil/app/pull/13", MergedAt: merged, Author: "x"},
		{Number: 14, Title: "", URL: "https://github.com/acme/app/pull/14", MergedAt: merged, Author: "x"},
	}}
	prec, err := f.svc.ReceivePRs(ctx, prs)
	if err != nil || prec.Created != 1 || prec.Dropped != 2 {
		t.Fatalf("pr receipt %+v %v", prec, err)
	}
	feats, _ := f.st.ListCXFeatures(ctx)
	if len(feats) != 1 || len(feats[0].PRs[0].Authors) != 2 || feats[0].PRs[0].Authors[0].Login != "jieun-dev" {
		t.Fatalf("features %+v", feats)
	}
	if _, err := f.svc.ReceivePRs(ctx, PRUpload{Repo: "acme/other"}); !errors.Is(err, ErrNotDesignated) {
		t.Fatalf("other repo: %v", err)
	}
	tg, err := f.svc.Targets(ctx)
	if err != nil || len(tg.Channels) != 1 || tg.Channels[0].Oldest != ts(1, 1) || tg.Repos[0].Repo != "acme/app" {
		t.Fatalf("targets %+v %v", tg, err)
	}
	if _, err := f.st.SetCXSettings(ctx, store.CXSettings{Days: 30, Channels: []string{"C0CXDESK1"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Targets(ctx); !errors.Is(err, ErrDisabled) {
		t.Fatalf("off: %v", err)
	}
	if _, err := f.svc.ReceiveFeedback(ctx, up); !errors.Is(err, ErrDisabled) {
		t.Fatalf("off upload: %v", err)
	}
}

// 후보 뽑기: 피드백 원문은 가명 처리(aisend)를 거쳐서만 나가고, 후보에는 근거 링크(슬랙 원문·PR)와 확신도가 붙는다.
// 확정 전 후보는 기능 수에 들어가지 않는다.
func TestSuggest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.st.CreateMember(ctx, store.NewMember{DisplayName: "고은비", MeetingCadenceDays: 14, FocusHoursPerDay: 5}); err != nil {
		t.Fatal(err)
	}
	if err := f.st.SyncMemberPseudonyms(ctx); err != nil {
		t.Fatal(err)
	}
	merged := now.Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	if _, err := f.svc.ReceivePRs(ctx, PRUpload{Repo: "acme/app", PRs: []IncomingPR{{Number: 12, Title: "예약 화면", URL: "https://github.com/acme/app/pull/12", MergedAt: merged, Author: "goeunbi"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReceiveFeedback(ctx, FeedbackUpload{ChannelID: "C0CXDESK1", Messages: []IncomingMessage{msg(5, 1, "고은비 님이 고친 예약 화면 너무 좋아요")}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.Suggest(ctx)
	if err != nil || res.Sent != 1 || res.Linked != 1 || res.Remaining != 0 {
		t.Fatalf("suggest %+v %v", res, err)
	}
	if len(f.gen.sent) != 1 || strings.Contains(f.gen.sent[0], "고은비") || strings.Contains(f.gen.sent[0], "acme.slack.com") {
		t.Fatalf("sent %q", f.gen.sent)
	}
	list, err := f.st.ListCXFeedback(ctx, store.CXFeedbackFilter{State: store.CXPending})
	if err != nil || len(list) != 1 {
		t.Fatalf("pending %v %v", list, err)
	}
	sg := list[0].Suggestion
	if sg == nil || *sg.Kind != "praise" || *sg.Confidence != 0.8 || *sg.FeatureTitle != "예약 화면" || strings.Join(sg.PRLinks, ",") != "https://github.com/acme/app/pull/12" ||
		!strings.HasPrefix(list[0].Permalink, "https://acme.slack.com/archives/C0CXDESK1/p") {
		t.Fatalf("candidate %+v %+v", list[0], sg)
	}
	feats, _ := f.st.ListCXFeatures(ctx)
	if feats[0].Counts != (store.CXKindCounts{Pending: 1}) {
		t.Fatalf("a candidate was counted: %+v", feats[0].Counts)
	}
	var purpose string
	if err := f.st.DB().QueryRow(`SELECT purpose FROM ai_calls`).Scan(&purpose); err != nil || purpose != string(aisend.PurposeCXLink) {
		t.Fatalf("ai call %q %v", purpose, err)
	}
	if again, err := f.svc.Suggest(ctx); err != nil || again.Sent != 0 || len(f.gen.sent) != 1 {
		t.Fatalf("resent %+v %v", again, err)
	}
}
