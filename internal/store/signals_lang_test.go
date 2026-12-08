package store

import (
	"context"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// A signal saved while the app ran in Korean reads in English after
// CHIRON_LANG changes: the basis is stored as message keys, not text.
func TestSignalBasisReadsInCurrentLanguage(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "민수", 40)
	sig, ok := rulesOf(refreshOpen(t, st))[m.ID+"/no_meeting"]
	if !ok || sig.Title != "면담한 지 오래됐어요" || !strings.HasPrefix(sig.Basis[0], "아직 면담 기록이 없어요") {
		t.Fatalf("Korean signal %+v", sig)
	}
	t.Setenv(i18n.EnvLang, "en")
	v, err := st.getSignalView(ctx, st.DB(), sig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Title != "It has been a while since the last 1:1" || v.NextStep != "Go over this in 1:1 prep." ||
		v.Basis[0] != "No 1:1 recorded yet (working together for 40 days)" || !strings.HasPrefix(v.Basis[1], "1:1 cadence 14 days") {
		t.Fatalf("English read of a Korean-saved signal: %q / %q / %q", v.Title, v.Basis, v.NextStep)
	}
}

// Rows saved before the message keys keep showing their saved text.
func TestSignalBasisOldRowsKeepText(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "민수", 1)
	exec(t, st, `INSERT INTO signals (id, member_id, rule_key, fingerprint, basis, state, created_at)
		VALUES ('s-old', ?, 'no_meeting', 'fp-old', '{"title":"옛 제목","lines":["옛 근거"],"next_step":"옛 다음","occurred_at":"2026-11-01T00:00:00.000Z","refs":{}}', 'open', ?)`, m.ID, day(1))
	v, err := st.getSignalView(context.Background(), st.DB(), "s-old")
	if err != nil {
		t.Fatal(err)
	}
	if v.Title != "옛 제목" || len(v.Basis) != 1 || v.Basis[0] != "옛 근거" || v.NextStep != "옛 다음" {
		t.Fatalf("old row %+v", v)
	}
}
