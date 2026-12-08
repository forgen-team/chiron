package signals

import (
	"regexp"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

var rawISODay = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// Basis lines carry their dates as date params: no raw "2026-11-06" in a
// screen sentence, in either language (oss-r5 M4 / r6 Y1).
func TestBasisDatesAreNotRawISO(t *testing.T) {
	at := time.Now().UTC().AddDate(0, 0, -3)
	lines := []i18n.Msg{
		msg("screen.signal.line.stress_seen", day("date", at), arg("quote", "Skipped the standup")),
		msg("screen.signal.line.last_meeting", day("date", at), arg("days", 3)),
		Interruption{Kind: "leave", StartsOn: at, EndsOn: at.AddDate(0, 0, 2)}.line(),
		Interruption{Kind: "oncall", StartsOn: at}.line(),
	}
	for _, lang := range []string{"en", "ko"} {
		t.Setenv(i18n.EnvLang, lang)
		for _, m := range lines {
			got := m.Text()
			if rawISODay.MatchString(got) {
				t.Errorf("%s: raw ISO date in %q", lang, got)
			}
			if b := m.Stored(); rawISODay.MatchString(b.Text()) {
				t.Errorf("%s: raw ISO date in stored %q", lang, b.Text())
			}
		}
	}
	t.Setenv(i18n.EnvLang, "en")
	want := i18n.DayText("en", fmtDay(at)) + "–" + i18n.DayText("en", fmtDay(at.AddDate(0, 0, 2)))
	if got := (Interruption{Kind: "leave", StartsOn: at, EndsOn: at.AddDate(0, 0, 2)}).line().Text(); got != "Interruption: leave "+want {
		t.Errorf("interruption span %q, want %q", got, "Interruption: leave "+want)
	}
}
