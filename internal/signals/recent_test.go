package signals

import (
	"testing"
	"time"
)

func TestRecentBadUsesFreshConfirmedChecksOnly(t *testing.T) {
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	mk := func(id string, axis StateAxis, daysAgo int, level Level, excluded bool) StateCheck {
		c, err := NewStateCheck(StateCheckRecord{ID: id, MemberID: "m", Axis: axis, ObservedAt: now.AddDate(0, 0, -daysAgo),
			Level: level, BasisNote: "근거", BasisMode: ModeSaid, Excluded: excluded, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	cases := []struct {
		name   string
		checks []StateCheck
		bad    int
		stale  bool
	}{
		{"stress 4 two days ago", []StateCheck{mk("a", AxisStress, 2, 4, false)}, 1, false},
		{"energy 2 and motivation 1", []StateCheck{mk("a", AxisEnergy, 1, 2, false), mk("b", AxisMotivation, 3, 1, false)}, 2, false},
		{"stress 3 is not bad", []StateCheck{mk("a", AxisStress, 2, 3, false)}, 0, false},
		{"bad but 22 days old", []StateCheck{mk("a", AxisStress, 22, 5, false)}, 0, true},
		{"excluded bad check", []StateCheck{mk("a", AxisStress, 2, 5, true)}, 0, false},
		{"unknown is not bad", []StateCheck{mk("a", AxisEnergy, 2, LevelUnknown, false)}, 0, false},
	}
	for _, tc := range cases {
		r := Recent(tc.checks, now, 0)
		if len(r.Bad) != tc.bad || r.Stale != tc.stale {
			t.Errorf("%s: bad %d stale %v, want %d %v", tc.name, len(r.Bad), r.Stale, tc.bad, tc.stale)
		}
	}
}
