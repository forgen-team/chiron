package feedbackdraft

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// enDraftGen answers in English from what it was sent: for each evidence one
// behaviour item (impact judged), one item with a positive trait and one with
// an emotion judgment — the last two must be dropped, the judged impact cleared.
type enDraftGen struct{ sent []string }

func (g *enDraftGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.sent = append(g.sent, req.System+"\n"+req.User)
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	e := in.Evidence[0]
	items := []map[string]any{
		item([]string{e.Ref}, "When the scope was open", "Listed 7 questions and agreed the scope first", "She was clearly frustrated before", e.Quote),
		item([]string{e.Ref}, "When the scope was open", "Meticulous and proactive about scope", nil, e.Quote),
		item([]string{e.Ref}, "When the scope was open", "Seems anxious, so asks many questions", nil, e.Quote),
		item([]string{e.Ref}, "In planning", "An introvert who prefers writing", nil, e.Quote),
	}
	b, err := json.Marshal(map[string]any{"items": items})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

// 영어로 쓴 금지 출력(끝에서 끝까지): 성격 단정·감정 판정·라벨 항목은 버리고, 감정 판정 영향은 비운다.
// 영어 이름은 가명으로만 나가고 돌아온 글에서 되돌려진다.
func TestMakeDropsEnglishJudgments(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	m, err := st.CreateMember(ctx, store.NewMember{DisplayName: "Sarah Kim", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	if _, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: m.ID, AxisKey: "intake", SourceKind: "manual",
		ObservedAt: now.AddDate(0, 0, -2).Truncate(24 * time.Hour).Format(store.TimeLayout), Mode: "did", Grade: "G1",
		Quote: "Sarah listed 7 questions and agreed the scope first", Situation: str("When the scope was open"),
		Behavior: str("Listed questions first"), Polarity: store.PolarityStrength}); err != nil {
		t.Fatal(err)
	}
	gen := &enDraftGen{}
	svc := &Service{Store: st, Sender: aisend.New(gen, st, st), Now: func() time.Time { return now }}
	d, err := svc.Make(ctx, m.ID, Request{Kind: KindStrength, AI: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != SourceAI || len(d.Items) != 1 || d.Dropped != 3 {
		t.Fatalf("draft %+v", d)
	}
	if it := d.Items[0]; it.Behavior != "Listed 7 questions and agreed the scope first" || it.Impact != "" {
		t.Errorf("kept item %+v", it)
	}
	if len(gen.sent) != 1 || strings.Contains(strings.ToLower(gen.sent[0]), "sarah") {
		t.Fatalf("sent %q", gen.sent)
	}
	if q := d.Items[0].Evidence[0].Quote; q != "Sarah listed 7 questions and agreed the scope first" {
		t.Errorf("quote not restored: %q", q)
	}
}
