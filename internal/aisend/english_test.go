package aisend

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 영어 이름(끝에서 끝까지, 실제 가명 사전): 팀원 등록으로 생긴 표기("Tom Lee"·"Tom"·"Lee")와 사용자가 더한
// 실명 표기(표시명 "Sally" ≠ 실명 "Sarah Kim")가 AI 로 가는 글·ai_calls 에서 모두 가려지고, 돌아온 글은
// 표시명으로 되돌려진다. 다른 낱말("Sarahs"·"Kimball")은 가려지지 않고 전송도 막지 않는다.
func TestSendEnglishNames(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	sally, err := st.CreateMember(ctx, store.NewMember{DisplayName: "Sally", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, store.NewMember{DisplayName: "Tom Lee", MeetingCadenceDays: 14, FocusHoursPerDay: 5}); err != nil {
		t.Fatal(err)
	}
	for _, s := range store.AutoSurfaces("Sarah Kim") {
		if _, err := st.AddPseudonym(ctx, store.NewPseudonym{Kind: "person", Surface: s, MemberID: &sally.ID}); err != nil {
			t.Fatal(err)
		}
	}
	gen := &fakeGen{}
	s := New(gen, st, st)
	note := "Sarah Kim (sarah.kim@acme.example, <@U012AB3CD>) said SARAH would ask KIM's lead; Kim, Sarah owns it. " +
		"Tom paired with sarah. The Sarahs list and Kimball's tests are unrelated."
	var sentUser string
	reply, err := s.Send(ctx, Request{Purpose: PurposeExtract, MemberID: sally.ID, Inputs: []string{note},
		Build: func(p []string) (Prompt, error) {
			sentUser = p[0]
			return Prompt{System: "Extract evidence.", User: p[0]}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	names, _, _ := strings.Cut(sentUser, "The Sarahs")
	for _, name := range []string{"sarah", "kim", "tom", "U012AB3CD", "acme.io"} {
		if strings.Contains(strings.ToLower(names), strings.ToLower(name)) {
			t.Errorf("sent text carries %q: %s", name, sentUser)
		}
	}
	if !strings.Contains(sentUser, "Sarahs") || !strings.Contains(sentUser, "Kimball's") {
		t.Errorf("other words were masked: %s", sentUser)
	}
	var sentText string
	if err := st.DB().QueryRow(`SELECT sent_text FROM ai_calls`).Scan(&sentText); err != nil || strings.Contains(strings.ToLower(sentText), "sarah kim") {
		t.Fatalf("ai_calls sent_text %q %v", sentText, err)
	}
	token := strings.Fields(sentUser)[0]
	got := pseudo.Restore(token+" asked "+token+"'s lead", reply.Table).Text
	if got != "Sally asked Sally's lead" {
		t.Errorf("restored %q", got)
	}
}
