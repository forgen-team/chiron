package i18n

import (
	"encoding/json"
	"testing"
	"time"
)

// A date param reads as a short date in the reader's language — the same
// form as the rest of the screen ("Nov 6" / "11월 6일") — never the raw
// "2026-11-06" (oss-r6 Y1), also after a JSON round trip (signals.basis).
func TestDayParamRendersShortDateInReaderLanguage(t *testing.T) {
	today = func() time.Time { return time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { today = time.Now })
	m := M("screen.signal.line.stress_seen", D("date", "2026-11-06"), P("quote", "Skipped the standup"))
	b, err := json.Marshal(m.Stored())
	if err != nil {
		t.Fatal(err)
	}
	var s Stored
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ lang, want string }{
		{"en", "Nov 6 I saw: “Skipped the standup”"},
		{"ko", "11월 6일 내가 봄: 「Skipped the standup」"},
	} {
		t.Setenv(EnvLang, c.lang)
		if got := m.Text(); got != c.want {
			t.Errorf("%s Msg %q, want %q", c.lang, got, c.want)
		}
		if got := s.Text(); got != c.want {
			t.Errorf("%s Stored %q, want %q (json %s)", c.lang, got, c.want, b)
		}
	}
}

func TestDayTextYearAndOddValues(t *testing.T) {
	today = func() time.Time { return time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { today = time.Now })
	for _, c := range []struct{ lang, in, want string }{
		{EN, "2026-01-02T00:00:00.000Z", "Jan 2"},
		{EN, "2025-11-27", "Nov 27, 2025"},
		{KO, "2025-11-27", "2025년 11월 27일"},
		{KO, "2026-12-04", "12월 4일"},
		{EN, "soon", "soon"},
		{KO, "2026-13-40", "2026-13-40"},
	} {
		if got := DayText(c.lang, c.in); got != c.want {
			t.Errorf("DayText(%s, %q) = %q, want %q", c.lang, c.in, got, c.want)
		}
	}
}
