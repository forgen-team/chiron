package i18n

import (
	"encoding/json"
	"testing"
)

// A stored message, nested labels included, survives JSON and renders in the
// language of the reader, not of the writer.
func TestStoredRendersInReaderLanguage(t *testing.T) {
	t.Setenv(EnvLang, "ko")
	m := M("screen.signal.line.check", P("date", "2026-11-15"), L("axis", M("screen.state_axis.stress")),
		L("level", M("screen.signal.word.level_unknown")), L("mode", M("screen.signal.word.mode_did")), P("note", "리뷰 세 건이 밀림"))
	if got := m.Text(); got != "2026-11-15 스트레스 모름 (내가 봄): 리뷰 세 건이 밀림" {
		t.Fatalf("Korean %q", got)
	}
	b, err := json.Marshal(m.Stored())
	if err != nil {
		t.Fatal(err)
	}
	var s Stored
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvLang, "en")
	if got := s.Text(); got != "2026-11-15 Stress unknown (I saw): 리뷰 세 건이 밀림" {
		t.Fatalf("English %q (json %s)", got, b)
	}
}
