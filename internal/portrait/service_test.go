package portrait

import (
	"context"
	"encoding/json"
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

// portraitGen answers the contract from what it was sent: a label and a works
// line per evidence axis (first two), feedback and push on e1, plus a judging
// label and a line citing a ref it was not sent (both must be dropped).
type portraitGen struct {
	mu    sync.Mutex
	sent  []string
	reply string
	// group: works and traits cite every ref of their axis (one behaviour seen several times).
	group bool
}

func (g *portraitGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.mu.Lock()
	g.sent = append(g.sent, req.System+"\n"+req.User)
	g.mu.Unlock()
	if g.reply != "" {
		return llm.MessagesResult{Text: g.reply, Model: "fake"}, nil
	}
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	labels, works, traits, seen := []map[string]any{}, []map[string]any{}, []map[string]any{}, map[string]bool{}
	for _, e := range in.Evidence {
		if seen[e.Axis] || len(labels) >= 2 {
			continue
		}
		seen[e.Axis] = true
		refs := []string{e.Ref}
		if g.group {
			refs = []string{}
			for _, o := range in.Evidence {
				if o.Axis == e.Axis {
					refs = append(refs, o.Ref)
				}
			}
		}
		labels = append(labels, map[string]any{"axis": e.Axis, "text": "새 라벨 " + e.Axis})
		works = append(works, map[string]any{"axis": e.Axis, "text": "근거대로 먼저 묻기 " + e.Axis, "why": "막히자 먼저 물은 일", "evidence": refs})
		traits = append(traits, map[string]any{"axis": e.Axis, "text": "막히면 먼저 묻는 편 " + e.Axis, "why": "막히자 먼저 물은 일", "evidence": refs})
	}
	labels = append(labels, map[string]any{"axis": in.Evidence[0].Axis, "text": "성실하다"})
	works = append(works, map[string]any{"axis": in.Evidence[0].Axis, "text": "지어낸 줄", "evidence": []string{"e99"}})
	choice := func(v string) map[string]any {
		return map[string]any{"value": v, "why": "글로 의견을 남긴 일", "evidence": []string{"e1"}}
	}
	b, err := json.Marshal(map[string]any{"labels": labels, "line": "새 한 줄", "traits": traits, "works": works, "avoid": []any{},
		"feedback": map[string]any{"where": choice("private"), "how": choice("question"), "medium": choice("written"), "note": nil, "evidence": []string{}},
		"push":     map[string]any{"title": "더 큰 설계 맡기기", "body": "다음 분기 설계 검토를 맡긴다", "why": "설계 검토를 먼저 맡겠다고 한 일", "evidence": []string{"e1"}}})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func (g *portraitGen) calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string{}, g.sent...)
}

type fixture struct {
	st     *store.SQLiteStore
	svc    *Service
	gen    *portraitGen
	member string
	other  string
	ids    map[string]string
}

var now = time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)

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
	f := fixture{st: st, gen: &portraitGen{}, ids: map[string]string{}}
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
	add := func(name, member, axis, polarity string, daysAgo int, quote string) {
		e, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: member, AxisKey: axis, SourceKind: "manual",
			ObservedAt: now.AddDate(0, 0, -daysAgo).Truncate(24 * time.Hour).Format(store.TimeLayout), Mode: "did", Grade: "G1",
			Quote: quote, Polarity: polarity})
		if err != nil {
			t.Fatal(err)
		}
		f.ids[name] = e.ID
	}
	add("ask", f.member, "blocked", store.PolarityStrength, 3, "막히자 반나절 안에 슬랙에 물었다")
	add("ask2", f.member, "blocked", store.PolarityStrength, 9, "막힌 일을 스탠드업에서 먼저 꺼냈다")
	add("late", f.member, "intake", store.PolarityCaution, 5, "범위가 열린 일을 이틀 동안 혼자 정리했다")
	add("excluded", f.member, "intake", store.PolarityStrength, 2, "잘못 적은 근거")
	add("others", f.other, "intake", store.PolarityStrength, 1, "민수가 일정표를 먼저 공유했다")
	if _, err := st.SetEvidenceExcluded(ctx, f.member, f.ids["excluded"], true, str("잘못 추출")); err != nil {
		t.Fatal(err)
	}
	hyp := func(axis, statement, polarity string, ids ...string) {
		if _, err := st.AddHypothesisWithEvidence(ctx, f.member, axis, store.NewHypothesis{Statement: statement, Polarity: polarity}, ids); err != nil {
			t.Fatal(err)
		}
	}
	hyp("blocked", "막힌 일은 반나절 안에 묻는다", store.PolarityStrength, f.ids["ask"], f.ids["ask2"])
	hyp("intake", "범위가 열린 일은 이틀 혼자 정리한 뒤 묻는다", store.PolarityCaution, f.ids["late"])
	return f
}

func TestRulesDraftListsHypothesesWithEvidence(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.svc.Sender = nil
	res, err := f.svc.Make(ctx, f.member, DraftRequest{AI: false})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != SourceRules || res.Fallback != "" || res.EvidenceCount != 3 {
		t.Fatalf("source %q fallback %q evidence %d", res.Source, res.Fallback, res.EvidenceCount)
	}
	p := res.Portrait
	if len(p.Works) != 1 || p.Works[0].Text != "막힌 일은 반나절 안에 묻는다" || p.Works[0].Origin != store.OriginAI {
		t.Fatalf("works %+v", p.Works)
	}
	if len(p.Works[0].Evidence) != 2 || p.Works[0].EvidenceCount != 2 || p.Works[0].AxisLabel == "" {
		t.Fatalf("works evidence %+v", p.Works[0])
	}
	if len(p.Avoid) != 1 || p.Avoid[0].AxisKey != "intake" || len(p.Labels) != 0 {
		t.Fatalf("avoid %+v labels %+v", p.Avoid, p.Labels)
	}
	if !strings.Contains(p.Line.Text, "막힌 일은 반나절 안에 묻는다") || p.Line.Origin != store.OriginAI {
		t.Fatalf("line %+v", p.Line)
	}
	if p.DraftSource != SourceRules || p.DraftedAt == nil {
		t.Fatalf("draft %v %v", p.DraftSource, p.DraftedAt)
	}
	got, err := f.svc.Get(ctx, f.member)
	if err != nil || len(got.Works) != 1 || got.UsableEvidence != 3 {
		t.Fatalf("get %+v %v", got, err)
	}
}

func TestAIDraftSendsOnlyUsableEvidenceAndDropsBadParts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != SourceAI || res.Fallback != "" {
		t.Fatalf("source %q fallback %q", res.Source, res.Fallback)
	}
	sent := f.gen.calls()
	if len(sent) != 1 {
		t.Fatalf("calls %d", len(sent))
	}
	for _, never := range []string{"잘못 적은 근거", "민수가 일정표", "지은"} {
		if strings.Contains(sent[0], never) {
			t.Fatalf("sent %q", never)
		}
	}
	p := res.Portrait
	if len(p.Labels) != 2 || res.Dropped < 2 {
		t.Fatalf("labels %+v dropped %d", p.Labels, res.Dropped)
	}
	for _, l := range p.Labels {
		if l.Text == "성실하다" || l.Confidence == "" {
			t.Fatalf("label %+v", l)
		}
	}
	if len(p.Works) != 2 || p.Line.Text != "새 한 줄" {
		t.Fatalf("works %+v line %+v", p.Works, p.Line)
	}
	if p.Feedback.Where != WherePrivate || p.Feedback.Medium != MediumWritten || len(p.Feedback.Evidence) != 1 || p.Feedback.Origin != store.OriginAI {
		t.Fatalf("feedback %+v", p.Feedback)
	}
	if p.Push.Title != "더 큰 설계 맡기기" || p.Push.Origin != store.OriginAI {
		t.Fatalf("push %+v", p.Push)
	}
	var purpose string
	if err := f.st.DB().QueryRow(`SELECT purpose FROM ai_calls WHERE source_kind = 'portrait'`).Scan(&purpose); err != nil || purpose != "portrait" {
		t.Fatalf("ai_calls purpose %q %v", purpose, err)
	}
}

func TestLeadEditsSurviveRedraft(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true})
	if err != nil {
		t.Fatal(err)
	}
	p := first.Portrait
	e := Edit{Line: "내가 쓴 한 줄"}
	for _, l := range p.Labels {
		e.Labels = append(e.Labels, EditItem{ID: l.ID, AxisKey: l.AxisKey, Text: l.Text})
	}
	e.Works = []EditItem{{ID: p.Works[0].ID, AxisKey: p.Works[0].AxisKey, Text: "내가 고친 줄"}, {ID: p.Works[1].ID, AxisKey: p.Works[1].AxisKey, Text: p.Works[1].Text}}
	e.Avoid = []EditItem{{AxisKey: "channel", Text: "급한 일을 밤에 메신저로 보내기"}}
	e.Feedback.Where, e.Feedback.How, e.Feedback.Medium = WherePublic, HowQuestion, MediumWritten
	e.Push.Title, e.Push.Body = p.Push.Title, p.Push.Body
	saved, err := f.svc.Save(ctx, f.member, e)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Line.Origin != store.OriginLead || saved.Works[0].Origin != store.OriginLead || saved.Works[1].Origin != store.OriginAI {
		t.Fatalf("after edit line %+v works %+v", saved.Line, saved.Works)
	}
	if len(saved.Works[0].Evidence) != 1 || saved.Avoid[0].Origin != store.OriginLead || saved.Feedback.Origin != store.OriginLead || saved.Push.Origin != store.OriginAI {
		t.Fatalf("after edit %+v", saved)
	}
	again, err := f.svc.Make(ctx, f.member, DraftRequest{AI: false})
	if err != nil {
		t.Fatal(err)
	}
	q := again.Portrait
	if q.Line.Text != "내가 쓴 한 줄" || q.Feedback.Where != WherePublic {
		t.Fatalf("lead line/feedback overwritten: %+v %+v", q.Line, q.Feedback)
	}
	if q.Works[0].Text != "내가 고친 줄" || len(q.Works) != 2 || q.Works[1].Text != "막힌 일은 반나절 안에 묻는다" {
		t.Fatalf("works after redraft %+v", q.Works)
	}
	if len(q.Avoid) != 2 || q.Avoid[0].Text != "급한 일을 밤에 메신저로 보내기" {
		t.Fatalf("avoid after redraft %+v", q.Avoid)
	}
	if len(q.Labels) != 2 || q.Push.Title != "더 큰 설계 맡기기" {
		t.Fatalf("rules draft must leave labels and push: %+v %+v", q.Labels, q.Push)
	}
	if _, err := f.svc.Save(ctx, f.member, Edit{Works: []EditItem{{AxisKey: "nope", Text: "x"}}}); err != ErrUnknownAxis {
		t.Fatalf("unknown axis: %v", err)
	}
}

func TestNoEvidenceSendsNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m, err := f.st.CreateMember(ctx, store.NewMember{DisplayName: "새 팀원", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.Make(ctx, m.ID, DraftRequest{AI: true})
	if err != nil || res.EvidenceCount != 0 || len(f.gen.calls()) != 0 || res.Portrait.DraftedAt != nil {
		t.Fatalf("res %+v err %v calls %d", res, err, len(f.gen.calls()))
	}
}

func TestAIUnavailableFallsBackToRules(t *testing.T) {
	f := newFixture(t)
	f.svc.AIReady = func(context.Context) bool { return false }
	res, err := f.svc.Make(context.Background(), f.member, DraftRequest{AI: true})
	if err != nil || res.Source != SourceRules || res.Fallback != FallbackUnavailable || len(f.gen.calls()) != 0 {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestUnusableReplyFallsBack(t *testing.T) {
	f := newFixture(t)
	f.gen.reply = `{"labels":[],"extra":1}`
	res, err := f.svc.Make(context.Background(), f.member, DraftRequest{AI: true})
	if err != nil || res.Source != SourceRules || res.Fallback != FallbackUnusableReply || len(res.Portrait.Works) != 1 {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestSummariesSkipArchivedAndDeleteCascades(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true}); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.Summaries(ctx)
	if err != nil || len(list) != 1 || list[0].MemberID != f.member || len(list[0].Labels) != 2 || list[0].Line != "새 한 줄" {
		t.Fatalf("summaries %+v %v", list, err)
	}
	archived := true
	if _, err := f.st.UpdateMember(ctx, f.member, store.MemberPatch{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if list, err = f.svc.Summaries(ctx); err != nil || len(list) != 0 {
		t.Fatalf("archived summaries %+v %v", list, err)
	}
	if err := f.st.DeleteMember(ctx, f.member); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.st.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM member_portraits) + (SELECT COUNT(*) FROM portrait_items)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("left %d %v", n, err)
	}
}

// 화면의 'AI 초안 · 근거 N개'와 '다시 계산 중': 자동 반영 근거 수, 재계산 대기·진행 여부.
func TestViewCountsAutoEvidenceAndRedrafting(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	busy := false
	f.svc.Busy = func(id string) bool { return busy && id == f.member }
	if _, err := f.st.DB().Exec(`UPDATE evidence SET auto_at = created_at WHERE id = ?`, f.ids["ask"]); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Get(ctx, f.member)
	if err != nil || v.UsableEvidence != 3 || v.AutoEvidence != 1 || v.Redrafting {
		t.Fatalf("view %+v err %v", v, err)
	}
	busy = true
	if v, _ = f.svc.Get(ctx, f.member); !v.Redrafting {
		t.Fatal("redrafting not shown")
	}
	res, err := f.svc.Make(ctx, f.member, DraftRequest{})
	if err != nil || res.Portrait.AutoEvidence != 1 {
		t.Fatalf("draft %+v %v", res.Portrait, err)
	}
}

// 근거를 모두 빼면 초안(ai) 부분은 비우고 팀장이 쓴 부분은 남긴다. AI 는 부르지 않는다.
func TestAllEvidenceTakenOutClearsTheDraft(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true}); err != nil {
		t.Fatal(err)
	}
	calls := len(f.gen.calls())
	rec, _ := f.st.GetPortrait(ctx, f.member)
	rec.Push = store.PortraitPush{Title: "설계 문서부터", PortraitField: store.PortraitField{Origin: store.OriginLead}}
	if err := f.st.SavePortrait(ctx, rec); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{f.ids["ask"], f.ids["ask2"], f.ids["late"]} {
		if _, err := f.st.SetEvidenceExcluded(ctx, f.member, id, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	res, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true})
	if err != nil || len(f.gen.calls()) != calls {
		t.Fatalf("err %v, calls %d → %d", err, calls, len(f.gen.calls()))
	}
	v := res.Portrait
	if len(v.Works)+len(v.Avoid)+len(v.Labels) != 0 || v.Line.Text != "" || v.Feedback.Origin != "" || v.Push.Title != "설계 문서부터" || v.DraftedAt == nil {
		t.Fatalf("portrait %+v", v)
	}
}

// 설계 결정 21: 대하는 법·6축 요약·피드백 칩마다 '왜: <행동> N번 (날짜)'와 그 원문이 붙는다.
// 같은 행동의 근거를 모두 묶어 세고(N), 근거가 2개 이하면 약한 판단으로 표시한다.
// 팀장이 칩을 바꾸면 그 칩의 근거만 떨어지고, 안 바꾼 칩의 근거는 남는다.
func TestJudgmentsCarryTheirWhy(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.gen.group = true
	res, err := f.svc.Make(ctx, f.member, DraftRequest{AI: true})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Portrait
	var blocked *ItemView
	for i := range p.Works {
		if p.Works[i].AxisKey == "blocked" {
			blocked = &p.Works[i]
		}
	}
	if blocked == nil || blocked.Basis == nil || blocked.Basis.Why != "막히자 먼저 물은 일" || blocked.Basis.Count != 2 || !blocked.Basis.Weak || len(blocked.Basis.Days) != 2 {
		t.Fatalf("works basis %+v", blocked)
	}
	if blocked.Basis.Posts[0].Text != "막히자 반나절 안에 슬랙에 물었다" {
		t.Fatalf("newest original first: %+v", blocked.Basis.Posts)
	}
	for _, l := range p.Labels {
		if l.Basis != nil {
			t.Fatalf("labels carry no why line: %+v", l)
		}
	}
	if len(p.Traits) != 2 || p.Traits[0].AxisLabel == "" || p.Traits[0].Basis.Count == 0 {
		t.Fatalf("traits %+v", p.Traits)
	}
	for _, k := range []string{"where", "how", "medium"} {
		if b, ok := p.Feedback.Basis[k]; !ok || b.Why != "글로 의견을 남긴 일" || b.Count != 1 || !b.Weak {
			t.Fatalf("feedback %s basis %+v", k, p.Feedback.Basis)
		}
	}
	if b := p.Push.Basis; b == nil || b.Why != "설계 검토를 먼저 맡겠다고 한 일" || b.Count != 1 || !b.Weak {
		t.Fatalf("push basis %+v", p.Push)
	}
	got, err := f.svc.Get(ctx, f.member)
	if err != nil || len(got.Traits) != 2 || got.Works[0].Basis == nil || got.Push.Basis == nil || got.Push.Basis.Why != "설계 검토를 먼저 맡겠다고 한 일" {
		t.Fatalf("stored view %+v %v", got, err)
	}

	e := Edit{Line: p.Line.Text}
	for _, it := range p.Works {
		e.Works = append(e.Works, EditItem{ID: it.ID, AxisKey: it.AxisKey, Text: it.Text})
	}
	e.Feedback.Where, e.Feedback.How, e.Feedback.Medium = WherePublic, p.Feedback.How, p.Feedback.Medium
	e.Push.Title, e.Push.Body = p.Push.Title, p.Push.Body
	saved, err := f.svc.Save(ctx, f.member, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.Feedback.Basis["where"]; ok {
		t.Fatalf("a changed chip keeps no basis: %+v", saved.Feedback.Basis)
	}
	if _, ok := saved.Feedback.Basis["how"]; !ok {
		t.Fatalf("an unchanged chip keeps its basis: %+v", saved.Feedback.Basis)
	}
	if saved.Push.Basis == nil {
		t.Fatalf("an unchanged direction keeps its basis: %+v", saved.Push)
	}
	e.Push.Title = "설계 문서부터"
	saved, err = f.svc.Save(ctx, f.member, e)
	if err != nil || saved.Push.Origin != store.OriginLead || saved.Push.Basis != nil {
		t.Fatalf("a direction the owner rewrote keeps no why: %+v %v", saved.Push, err)
	}
}
