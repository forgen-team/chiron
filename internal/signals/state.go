package signals

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// StateAxis is a state axis key (axes.key with kind = state). The four
// axes are fixed.
type StateAxis string

const (
	AxisStress     StateAxis = "st_stress"
	AxisMotivation StateAxis = "st_motivation"
	AxisEnergy     StateAxis = "st_energy"
	AxisEngagement StateAxis = "st_engagement"
)

// StateAxes lists the state axes in display order.
var StateAxes = []StateAxis{AxisStress, AxisMotivation, AxisEnergy, AxisEngagement}

// stateAxisLabel and badHigh follow the legend: stress is bad when high
// (≥4), motivation·energy·engagement when low (≤2). The labels are message keys.
var stateAxisLabel = map[StateAxis]string{
	AxisStress: "screen.state_axis.stress", AxisMotivation: "screen.state_axis.motivation",
	AxisEnergy: "screen.state_axis.energy", AxisEngagement: "screen.state_axis.engagement",
}

func (a StateAxis) badHigh() bool { return a == AxisStress }

// Label is the screen name of the axis in i18n.Lang() ("" for an unknown axis).
func (a StateAxis) Label() string {
	key, ok := stateAxisLabel[a]
	if !ok {
		return ""
	}
	return i18n.T(key)
}

// labelMsg is the axis name as a message arg.
func (a StateAxis) labelMsg() i18n.Msg {
	if key, ok := stateAxisLabel[a]; ok {
		return i18n.M(key)
	}
	return i18n.M("screen.signal.word.plain", i18n.P("text", string(a)))
}

// Level is a state check value 1..5; LevelUnknown (0) is state_checks.level
// NULL, "체크했지만 모름".
type Level int

const LevelUnknown Level = 0

// Mode is state_checks.basis_mode.
type Mode string

const (
	ModeSaid Mode = "said" // 본인이 말함
	ModeDid  Mode = "did"  // 내가 봄
)

func (m Mode) label() i18n.Msg {
	if m == ModeSaid {
		return i18n.M("screen.signal.word.mode_said")
	}
	return i18n.M("screen.signal.word.mode_did")
}

// StateCheckRecord mirrors one state_checks row. Every row of that table
// is a value the user chose; AI candidates live in state_candidates and have
// no record type here.
type StateCheckRecord struct {
	ID             string
	MemberID       string
	Axis           StateAxis
	ObservedAt     time.Time
	Level          Level
	BasisNote      string
	BasisMode      Mode
	CandidateID    string // set when the user confirmed an AI candidate
	SupersedesID   string
	OverrideReason string
	Excluded       bool // excluded_at is set
	CreatedAt      time.Time
}

// StateCheck is a validated, user-confirmed check. It can only be built with
// NewStateCheck, so a zero value or a hand-made literal — the way an
// unconfirmed AI candidate would get in — is rejected by Evaluate (2
// "상태 자동 판정" 금지).
type StateCheck struct {
	StateCheckRecord
	confirmed bool
}

// NewStateCheck validates one state_checks row.
func NewStateCheck(r StateCheckRecord) (StateCheck, error) {
	bad := func(msg string) (StateCheck, error) {
		return StateCheck{}, fmt.Errorf("%w: state check %q: %s", ErrInvalidInput, r.ID, msg)
	}
	switch {
	case r.ID == "" || r.MemberID == "":
		return bad("id and member id are required")
	case r.Axis.Label() == "":
		return bad("unknown state axis " + string(r.Axis))
	case r.Level < LevelUnknown || r.Level > 5:
		return bad("level must be 1..5 or unknown")
	case r.ObservedAt.IsZero():
		return bad("observed_at is required")
	case strings.TrimSpace(r.BasisNote) == "":
		return bad("basis note is required")
	case r.BasisMode != ModeSaid && r.BasisMode != ModeDid:
		return bad("basis mode must be said or did")
	case r.SupersedesID != "" && strings.TrimSpace(r.OverrideReason) == "":
		return bad("override needs a reason")
	case r.SupersedesID == r.ID:
		return bad("a check cannot supersede itself")
	}
	return StateCheck{StateCheckRecord: r, confirmed: true}, nil
}

// Known reports whether the check has a 1..5 value (not '모름').
func (c StateCheck) Known() bool { return c.Level != LevelUnknown }

// badness maps a level so that higher is always the bad side: stress as is,
// the others mirrored (6 − level). A level is "나쁨" when badness ≥ 4.
func (c StateCheck) badness() int {
	if c.Axis.badHigh() {
		return int(c.Level)
	}
	return 6 - int(c.Level)
}

func (c StateCheck) isBad() bool { return c.Known() && c.badness() >= 4 }

func (c StateCheck) levelText() i18n.Msg {
	if !c.Known() {
		return i18n.M("screen.signal.word.level_unknown")
	}
	return i18n.M("screen.signal.word.plain", i18n.P("text", int(c.Level)))
}

// line is one basis line: "2026-11-15 스트레스 4 (내가 봄): 리뷰 세 건이 밀림".
func (c StateCheck) line() i18n.Msg {
	return i18n.M("screen.signal.line.check", day("date", c.ObservedAt), i18n.L("axis", c.Axis.labelMsg()),
		i18n.L("level", c.levelText()), i18n.L("mode", c.BasisMode.label()), i18n.P("note", strings.TrimSpace(c.BasisNote)))
}

// Effective returns the checks graphs and signals may use:
// excluded checks and every superseded original are dropped. A superseded
// original stays out even when its replacement is later excluded — [추정]
// says "덮어쓰인 원래 값은 신호를 만들지 않는다" without exception, and
// the user can restore it explicitly. Order: observed day, created_at, id.
func Effective(checks []StateCheck) []StateCheck {
	superseded := map[string]bool{}
	for _, c := range checks {
		if c.SupersedesID != "" {
			superseded[c.SupersedesID] = true
		}
	}
	var out []StateCheck
	for _, c := range checks {
		if c.confirmed && !c.Excluded && !superseded[c.ID] {
			out = append(out, c)
		}
	}
	sortChecks(out)
	return out
}

func sortChecks(cs []StateCheck) {
	sort.SliceStable(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if !dayOf(a.ObservedAt).Equal(dayOf(b.ObservedAt)) {
			return a.ObservedAt.Before(b.ObservedAt)
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}

// CurrentValue is the 현재 값 of one axis.
type CurrentValue struct {
	Check   StateCheck // valid only when Found
	Found   bool
	AgeDays int
	Stale   bool // "오래됨": older than the recency days; not used by state_low_streak
}

// Current returns the latest effective check of axis (it may be '모름').
// recencyDays ≤ 0 means DefaultStateRecencyDays.
func Current(checks []StateCheck, axis StateAxis, now time.Time, recencyDays int) CurrentValue {
	if recencyDays <= 0 {
		recencyDays = DefaultStateRecencyDays
	}
	eff := axisChecks(Effective(checks), axis)
	if len(eff) == 0 {
		return CurrentValue{}
	}
	last := eff[len(eff)-1]
	age := daysBetween(last.ObservedAt, now)
	return CurrentValue{Check: last, Found: true, AgeDays: age, Stale: age > recencyDays}
}

// axisChecks keeps the (already ordered) checks of one axis.
func axisChecks(eff []StateCheck, axis StateAxis) []StateCheck {
	var out []StateCheck
	for _, c := range eff {
		if c.Axis == axis {
			out = append(out, c)
		}
	}
	return out
}

// knownChecks drops '모름'. Rules compare only real values; a '모름' check
// neither breaks nor extends a run and no value is filled in (보간 없음).
func knownChecks(cs []StateCheck) []StateCheck {
	var out []StateCheck
	for _, c := range cs {
		if c.Known() {
			out = append(out, c)
		}
	}
	return out
}

// DefaultQuietGapDays: a member whose last state check is older than 21 days
// gets a quiet home notice, not a signal ((나) [제안값]).
const DefaultQuietGapDays = 21

// QuietNotice is the O17 "홈에 조용히 표시" line for one member.
type QuietNotice struct {
	MemberID    string
	LastCheckAt time.Time // zero when there is no check yet
	DaysSince   int
	Text        string
}

func quietNotice(v *view) (QuietNotice, bool) {
	if len(v.effective) == 0 {
		// [추정] a member with no check at all also gets the quiet line: the
		// notice exists to shorten empty stretches.
		return QuietNotice{MemberID: v.m.MemberID, Text: i18n.T("screen.signal.quiet_no_check")}, true
	}
	last := latestCheck(v.effective)
	days := daysBetween(last.ObservedAt, v.now)
	if days <= DefaultQuietGapDays {
		return QuietNotice{}, false
	}
	return QuietNotice{
		MemberID: v.m.MemberID, LastCheckAt: last.ObservedAt, DaysSince: days,
		Text: lastCheckMsg(last.ObservedAt, days).Text(),
	}, true
}

// latestCheck is the last of an ordered non-empty list.
func latestCheck(eff []StateCheck) StateCheck { return eff[len(eff)-1] }
