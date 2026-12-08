package signals

import "time"

// Bad reports whether the check is on the axis' bad side (stress ≥4,
// motivation·energy·engagement ≤2). '모름' is never bad.
func (c StateCheck) Bad() bool { return c.isBad() }

// RecentState is one member's state as the allocation sees it (상태 연결).
type RecentState struct {
	// Bad holds the current values that are recent (within the recency days)
	// and on the bad side, in axis order.
	Bad []CurrentValue
	// Stale: there are checks but every axis' current value is older than the
	// recency days — the allocation shows "상태 기록 오래됨" only.
	Stale bool
	// Any: the member has at least one effective check.
	Any bool
}

// Recent evaluates the "최근 나쁨" rule: the latest effective check of
// any state axis within recencyDays (0 → default) is bad.
func Recent(checks []StateCheck, now time.Time, recencyDays int) RecentState {
	var out RecentState
	fresh := false
	for _, axis := range StateAxes {
		cv := Current(checks, axis, now, recencyDays)
		if !cv.Found {
			continue
		}
		out.Any = true
		if cv.Stale {
			continue
		}
		fresh = true
		if cv.Check.isBad() {
			out.Bad = append(out.Bad, cv)
		}
	}
	out.Stale = out.Any && !fresh
	return out
}
